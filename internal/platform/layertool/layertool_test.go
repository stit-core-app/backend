package layertool_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
	"git.stit.tech/stit-core/golibinfra/logkit"
)

// fake — поведение подставной утилиты: тестовый бинарь, запущенный как «python -I -B <скрипт> …», читает его из файла
// скрипта — окружение утилиты задаёт Check, через него не передать.
type fake struct {
	Stdout string   `json:"stdout"`
	Stderr string   `json:"stderr"`
	Repeat int      `json:"repeat"`
	Exit   int      `json:"exit"`
	Sleep  int      `json:"sleep_ms"`
	Record string   `json:"record"`
	Child  string   `json:"child"` // поведение потомка, который держит stdout утилиты
	Swap   []string `json:"swap"`  // папка форка и ссылка, которой её подменить во время работы
	Echo   bool     `json:"echo"`  // находка, чей текст — карта, которую получила утилита
	Build  string   `json:"build"` // map.md, который build кладёт рядом с картой
	Copy   string   `json:"copy"`  // папка, куда утилита копирует рабочую папку — снимок, который она видела
}

// call — что подставная утилита получила: аргументы, окружение, рабочую папку и файлы папки --repo.
type call struct {
	Args  []string `json:"args"`
	Env   []string `json:"env"`
	Dir   string   `json:"dir"`
	Files []string `json:"files"`
}

func TestMain(m *testing.M) {
	if len(os.Args) > 3 && os.Args[1] == "-I" && os.Args[2] == "-B" {
		script := os.Args[3]
		if script == "-c" && len(os.Args) > 5 {
			script = os.Args[5] // код слияния: первый его аргумент — скрипт помощника
		}
		// syscall.Exit — мимо хуков выхода: бинарь с покрытием без GOCOVERDIR написал бы в stderr утилиты своё.
		syscall.Exit(runFake(script))
	}
	os.Exit(m.Run())
}

func runFake(script string) int {
	data, err := os.ReadFile(script)
	if err != nil {
		return 3
	}
	var f fake
	if json.Unmarshal(data, &f) != nil {
		return 3
	}
	args := os.Args[1:]
	if f.Record != "" {
		dir, _ := os.Getwd()
		rec, err := json.Marshal(call{Args: args, Env: os.Environ(), Dir: dir, Files: files(dir)})
		if err != nil || os.WriteFile(f.Record, rec, 0o600) != nil {
			return 3
		}
	}
	if f.Child != "" {
		child := exec.CommandContext(context.Background(), os.Args[0], "-I", "-B", f.Child)
		child.Stdout = os.Stdout
		if child.Start() != nil {
			return 3
		}
	}
	if len(f.Swap) == 2 && (os.Rename(f.Swap[0], f.Swap[0]+".old") != nil || os.Symlink(f.Swap[1], f.Swap[0]) != nil) {
		return 3
	}
	out := strings.Repeat(f.Stdout, max(f.Repeat, 1))
	if f.Echo {
		text, err := os.ReadFile(args[len(args)-1])
		if err != nil {
			return 3
		}
		echo, err := json.Marshal([]layertool.Finding{{Map: "clinic", Code: "XPM-ECHO", Severity: "info", Message: string(text), File: "map.yaml"}})
		if err != nil {
			return 3
		}
		out = string(echo)
	}
	if f.Build != "" && os.WriteFile(filepath.Join(filepath.Dir(args[len(args)-1]), "map.md"), []byte(f.Build), 0o600) != nil {
		return 3
	}
	if f.Copy != "" && copyDir(f.Copy) != nil {
		return 3
	}
	time.Sleep(time.Duration(f.Sleep) * time.Millisecond)
	os.Stdout.WriteString(out)
	os.Stderr.WriteString(f.Stderr)
	return f.Exit
}

// copyDir — файлы рабочей папки в папку to по тем же путям.
func copyDir(to string) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	for _, name := range files(dir) {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		dst := filepath.Join(to, filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(dst), 0o700), os.WriteFile(dst, data, 0o600)); err != nil {
			return err
		}
	}
	return nil
}

// files — файлы папки от её корня, через «/».
func files(dir string) []string {
	var out []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out
}

// sandbox — папка проектов с форком (схемы утилиты и карта clinic), копия утилиты, чей скрипт — поведение подставной
// утилиты, и своя папка снимков.
type sandbox struct {
	projects, fork, tools string
	cfg                   layertool.Config
}

func newSandbox(t *testing.T, f fake) sandbox {
	t.Helper()
	projects := t.TempDir()
	fork := filepath.Join(projects, "strategy")
	writeSchemas(t, fork, "")
	writeFile(t, filepath.Join(fork, "docs", "xpm", "clinic", "map.yaml"), "xpm: 4\n")
	tools := t.TempDir()
	writeFile(t, filepath.Join(tools, "manifest.json"), string(realManifest(t)))
	writeFile(t, filepath.Join(tools, "xpm-deep-dive", "scripts", "xpm.py"), spec(t, f))
	self, err := os.Executable()
	require.NoError(t, err)
	return sandbox{
		projects: projects, fork: fork, tools: tools,
		cfg: layertool.Config{ProjectsDir: projects, ToolsDir: tools, Python: self, TempDir: t.TempDir(), Timeout: 30 * time.Second},
	}
}

func (s sandbox) tool(t *testing.T) *layertool.Tool {
	t.Helper()
	tool, err := layertool.New(s.cfg)
	require.NoError(t, err)
	return tool
}

// snapshots — снимки, которые остались в папке снимков песочницы.
func (s sandbox) snapshots(t *testing.T) []string {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(s.cfg.TempDir, "layertool-*"))
	require.NoError(t, err)
	return left
}

func spec(t *testing.T, f fake) string {
	t.Helper()
	data, err := json.Marshal(f)
	require.NoError(t, err)
	return string(data)
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(data), 0o644))
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
	require.NoError(t, os.Symlink(target, link))
}

// realManifest — manifest.json копии утилиты в репо: его отпечатки схем сверяет VerifyFork.
func realManifest(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "layer-tools", "manifest.json"))
	require.NoError(t, err)
	return data
}

func reference(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return string(data)
}

// Check зовёт утилиту без shell: Python -I -B, скрипт копии, check --json по карте снимка, рабочая папка — снимок,
// окружение — только своё. В снимке — файлы папки карты без вложенных папок, map.yaml соседних карт и подготовка карты;
// после проверки снимка нет. Вывод — находки эталона check --json примера с адресами карты песочницы.
func TestCheck_RunsUtility(t *testing.T) {
	t.Parallel()
	record := filepath.Join(t.TempDir(), "call.json")
	s := newSandbox(t, fake{Stdout: strings.ReplaceAll(reference(t, "clinic-check.json"), "zapis-k-vrachu", "clinic"), Record: record})
	for _, name := range []string{
		"docs/xpm/clinic/map.md", "docs/xpm/clinic/map.comments.yaml", "docs/xpm/clinic/drafts/old.yaml",
		"docs/xpm/other/map.yaml", "docs/xpm/other/map.md", "docs/xpm/README.md", "docs/xpm/empty/notes.md",
		".claude/skills/entrypoint/state/xpm/clinic/prep.yaml", ".claude/skills/entrypoint/state/xpm/other/prep.yaml",
		".claude/skills/entrypoint/state/xpm/clinic/transcripts.yaml", "docs/business/material.md",
	} {
		writeFile(t, filepath.Join(s.fork, filepath.FromSlash(name)), name+"\n")
	}

	names := []string{
		"docs/xpm/clinic/map.yaml", "docs/xpm/clinic/map.comments.yaml", "docs/xpm/clinic/map.changes.yaml",
		".claude/skills/entrypoint/state/xpm/clinic/prep.yaml", ".claude/skills/entrypoint/state/xpm/clinic/transcripts.yaml",
	}
	findings, files, err := s.tool(t).Check(t.Context(), s.fork, "clinic", names)
	require.NoError(t, err)
	require.Equal(t, []layertool.File{
		{Name: names[0], Data: []byte("xpm: 4\n")},
		{Name: names[1], Data: []byte(names[1] + "\n")},
		{Name: names[2], Absent: true},
		{Name: names[3], Data: []byte(names[3] + "\n")},
		{Name: names[4], Data: []byte(names[4] + "\n")},
	}, files, "the files of the snapshot read")
	require.Len(t, findings, 8)
	require.Equal(t, "XPM-C06", findings[0].Code)
	require.Equal(t, "warning", findings[0].Severity)
	require.Equal(t, "xpm:point:clinic/8", *findings[0].Ref)
	require.Equal(t, "map.yaml", findings[0].File)
	require.Nil(t, findings[0].Item)

	data, err := os.ReadFile(record)
	require.NoError(t, err)
	var got call
	require.NoError(t, json.Unmarshal(data, &got))
	snapshot := got.Args[6]
	require.Equal(t, s.cfg.TempDir, filepath.Dir(snapshot))
	require.True(t, strings.HasPrefix(filepath.Base(snapshot), "layertool-"))
	tmp, err := filepath.EvalSymlinks(s.cfg.TempDir)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(tmp, filepath.Base(snapshot)), got.Dir)
	script := filepath.Join(s.tools, "xpm-deep-dive", "scripts", "xpm.py")
	require.Equal(t, []string{
		"-I", "-B", script, "check", "--json", "--repo", snapshot,
		filepath.Join(snapshot, "docs", "xpm", "clinic", "map.yaml"),
	}, got.Args)
	require.Equal(t, []string{"HOME=/tmp", "LANG=C.UTF-8", "XPM_NOVENV=1", "CONTEXT_NOVENV=1"}, got.Env)
	require.Equal(t, []string{
		".claude/skills/entrypoint/state/xpm/clinic/prep.yaml", ".claude/skills/entrypoint/state/xpm/clinic/transcripts.yaml",
		"docs/xpm/clinic/map.comments.yaml", "docs/xpm/clinic/map.md", "docs/xpm/clinic/map.yaml",
		"docs/xpm/other/map.yaml",
	}, got.Files)
	require.NoDirExists(t, snapshot, "the snapshot is gone after the check")
}

// Утилита читает снимок: папку карты, подменённую ссылкой наружу уже во время проверки, она не видит.
func TestCheck_ReadsSnapshot(t *testing.T) {
	t.Parallel()
	secret := t.TempDir()
	writeFile(t, filepath.Join(secret, "map.yaml"), "token\n")
	s := newSandbox(t, fake{})
	folder := filepath.Join(s.fork, "docs", "xpm", "clinic")
	writeFile(t, filepath.Join(s.tools, "xpm-deep-dive", "scripts", "xpm.py"), spec(t, fake{Echo: true, Swap: []string{folder, secret}}))

	findings, files, err := s.tool(t).Check(t.Context(), s.fork, "clinic", []string{"docs/xpm/clinic/map.yaml"})
	require.NoError(t, err)
	require.Len(t, findings, 1)
	require.Equal(t, "xpm: 4\n", findings[0].Message)
	require.Equal(t, []layertool.File{{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}}, files,
		"the checked bytes go back, not the file swapped in after the snapshot")
	target, err := os.Readlink(folder)
	require.NoError(t, err)
	require.Equal(t, secret, target, "the folder was swapped while the utility ran")
}

// Код 1 — находки вместе с ErrLayerCheckFailed; код 2, вывод не по форме, находка не этой карты или без правила, текста
// и файла, предел вывода, таймаут, потомок с трубой вывода и утилита, которая не запустилась, — ErrLayerUtilityFailed.
func TestCheck_Outcomes(t *testing.T) {
	t.Parallel()
	finding := `{"map": "clinic", "code": "XPM-S03", "severity": "error", "message": "ссылка", "node": "3",` +
		` "link": null, "ref": "xpm:point:clinic/3", "field": null, "file": "map.yaml", "item": null}`
	with := func(old, replacement string) string { return "[" + strings.Replace(finding, old, replacement, 1) + "]" }
	for _, tc := range []struct {
		name     string
		fake     fake
		child    bool
		cfg      func(*layertool.Config)
		findings int
		err      error
		words    string
		within   time.Duration
	}{
		{name: "error findings", fake: fake{Stdout: "[" + finding + "]", Exit: 1}, findings: 1, err: layertool.ErrLayerCheckFailed},
		{name: "no findings", fake: fake{Stdout: "[]\n"}},
		{name: "usage error", fake: fake{Stdout: "[]", Stderr: "xpm.py: карта не найдена\n", Exit: 2}, err: layertool.ErrLayerUtilityFailed, words: "exit 2: xpm.py: карта не найдена"},
		{name: "not json", fake: fake{Stdout: "ok"}, err: layertool.ErrLayerUtilityFailed, words: "output:"},
		{name: "null", fake: fake{Stdout: "null"}, err: layertool.ErrLayerUtilityFailed, words: "not one list"},
		{name: "two lists", fake: fake{Stdout: "[] []"}, err: layertool.ErrLayerUtilityFailed, words: "not one list"},
		{name: "bracket after the list", fake: fake{Stdout: "[]]"}, err: layertool.ErrLayerUtilityFailed, words: "not one list"},
		{name: "brace after the list", fake: fake{Stdout: "[]}"}, err: layertool.ErrLayerUtilityFailed, words: "not one list"},
		{name: "unknown field", fake: fake{Stdout: with(`"item": null`, `"item": null, "extra": 1`)}, err: layertool.ErrLayerUtilityFailed, words: "extra"},
		{name: "unknown severity", fake: fake{Stdout: with(`"severity": "error"`, `"severity": "fatal"`)}, err: layertool.ErrLayerUtilityFailed, words: `severity "fatal"`},
		{name: "another map", fake: fake{Stdout: with(`"map": "clinic"`, `"map": "other"`)}, err: layertool.ErrLayerUtilityFailed, words: `of map "other"`},
		{name: "no code", fake: fake{Stdout: with(`"code": "XPM-S03"`, `"code": ""`)}, err: layertool.ErrLayerUtilityFailed, words: `finding ""`},
		{name: "no message", fake: fake{Stdout: with(`"message": "ссылка"`, `"message": ""`)}, err: layertool.ErrLayerUtilityFailed, words: `finding "XPM-S03"`},
		{name: "no file", fake: fake{Stdout: with(`"file": "map.yaml"`, `"file": ""`)}, err: layertool.ErrLayerUtilityFailed, words: `finding "XPM-S03"`},
		{name: "stdout over the limit", fake: fake{Stdout: "[]", Repeat: 9}, cfg: func(c *layertool.Config) { c.MaxStdout = 17 }, err: layertool.ErrLayerUtilityFailed, words: "over the limit"},
		{name: "stdout at the limit", fake: fake{Stdout: "[]", Stderr: "x"}, cfg: func(c *layertool.Config) { c.MaxStdout, c.MaxStderr = 2, 1 }},
		{name: "stderr over the limit", fake: fake{Stdout: "[]", Stderr: "xx"}, cfg: func(c *layertool.Config) { c.MaxStderr = 1 }, err: layertool.ErrLayerUtilityFailed, words: "over the limit"},
		{name: "timeout", fake: fake{Stdout: "[]", Sleep: 10_000}, cfg: func(c *layertool.Config) { c.Timeout = 100 * time.Millisecond }, err: context.DeadlineExceeded},
		{name: "child holds stdout", fake: fake{Stdout: "[]"}, child: true, err: layertool.ErrLayerUtilityFailed, words: "WaitDelay", within: 5 * time.Second},
		{name: "no python", cfg: func(c *layertool.Config) { c.Python = filepath.Join(c.ToolsDir, "python3") }, err: fs.ErrNotExist},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := tc.fake
			if tc.child {
				f.Child = filepath.Join(t.TempDir(), "child.json")
				writeFile(t, f.Child, spec(t, fake{Sleep: 10_000}))
			}
			s := newSandbox(t, f)
			if tc.cfg != nil {
				tc.cfg(&s.cfg)
			}
			started := time.Now()
			findings, _, err := s.tool(t).Check(t.Context(), s.fork, "clinic", nil)
			require.Less(t, time.Since(started), cmp.Or(tc.within, 10*time.Second), "a timeout stops the utility, not waits for it")
			require.Len(t, findings, tc.findings)
			require.Empty(t, s.snapshots(t))
			if tc.err == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.err)
			if !errors.Is(tc.err, layertool.ErrLayerCheckFailed) {
				require.ErrorIs(t, err, layertool.ErrLayerUtilityFailed)
			}
			require.Contains(t, err.Error(), tc.words)
		})
	}
}

// Форк — только внутри папки проектов; в снимок идут только обычные файлы в пределах на файл и на сумму: ссылка,
// transcripts — файл карты вне снимка утилиты: Check дочитывает его тем же чтением.
const transcripts = ".claude/skills/entrypoint/state/xpm/clinic/transcripts.yaml"

// FIFO и файл сверх предела — ErrForkFile; схемы форка не те — ErrFormatVersionMismatch. Утилиту ни один не зовёт, и
// снимка после отказа нет.
func TestCheck_Refused(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		arrange func(t *testing.T, s sandbox) (fork, slug string)
		cfg     func(c *layertool.Config)
		err     error
		words   string
	}{
		{name: "fork outside", arrange: func(t *testing.T, s sandbox) (string, string) {
			outside := filepath.Join(t.TempDir(), "strategy")
			writeSchemas(t, outside, "")
			writeFile(t, filepath.Join(outside, "docs", "xpm", "clinic", "map.yaml"), "xpm: 4\n")
			return outside, "clinic"
		}, err: layertool.ErrOutsideProjects},
		{name: "fork link outside", arrange: func(t *testing.T, s sandbox) (string, string) {
			outside := t.TempDir()
			writeSchemas(t, outside, "")
			writeFile(t, filepath.Join(outside, "docs", "xpm", "clinic", "map.yaml"), "xpm: 4\n")
			symlink(t, outside, filepath.Join(s.projects, "link"))
			return filepath.Join(s.projects, "link"), "clinic"
		}, err: fs.ErrNotExist},
		{name: "no fork", arrange: func(t *testing.T, s sandbox) (string, string) {
			return filepath.Join(s.projects, "none"), "clinic"
		}, err: fs.ErrNotExist},
		{name: "projects directory itself", arrange: func(t *testing.T, s sandbox) (string, string) {
			return s.projects, "clinic"
		}, err: layertool.ErrOutsideProjects},
		{name: "fork is a file", arrange: func(t *testing.T, s sandbox) (string, string) {
			writeFile(t, filepath.Join(s.projects, "file"), "x\n")
			return filepath.Join(s.projects, "file"), "clinic"
		}, words: "not a directory"},
		{name: "map link outside", arrange: func(t *testing.T, s sandbox) (string, string) {
			secret := filepath.Join(t.TempDir(), "secret")
			writeFile(t, secret, "token\n")
			symlink(t, secret, filepath.Join(s.fork, "docs", "xpm", "leak", "map.yaml"))
			return s.fork, "leak"
		}, err: layertool.ErrForkFile},
		{name: "map folder link to another map", arrange: func(t *testing.T, s sandbox) (string, string) {
			symlink(t, "clinic", filepath.Join(s.fork, "docs", "xpm", "alias"))
			return s.fork, "alias"
		}, err: layertool.ErrForkFile},
		{name: "map link to another map", arrange: func(t *testing.T, s sandbox) (string, string) {
			symlink(t, filepath.Join("..", "clinic", "map.yaml"), filepath.Join(s.fork, "docs", "xpm", "alias", "map.yaml"))
			return s.fork, "alias"
		}, err: layertool.ErrForkFile},
		{name: "prep link outside", arrange: func(t *testing.T, s sandbox) (string, string) {
			secret := filepath.Join(t.TempDir(), "prep.yaml")
			writeFile(t, secret, "map: other\n")
			symlink(t, secret, filepath.Join(s.fork, ".claude", "skills", "entrypoint", "state", "xpm", "clinic", "prep.yaml"))
			return s.fork, "clinic"
		}, err: layertool.ErrForkFile},
		{name: "context file link outside", arrange: func(t *testing.T, s sandbox) (string, string) {
			secret := filepath.Join(t.TempDir(), "map.comments.yaml")
			writeFile(t, secret, "comments: []\n")
			symlink(t, secret, filepath.Join(s.fork, "docs", "xpm", "clinic", "map.comments.yaml"))
			return s.fork, "clinic"
		}, err: layertool.ErrForkFile},
		{name: "neighbour map folder link outside", arrange: func(t *testing.T, s sandbox) (string, string) {
			outside := t.TempDir()
			writeFile(t, filepath.Join(outside, "map.yaml"), "xpm: 4\n")
			symlink(t, outside, filepath.Join(s.fork, "docs", "xpm", "other"))
			return s.fork, "clinic"
		}, err: layertool.ErrForkFile},
		{name: "transcripts link outside", arrange: func(t *testing.T, s sandbox) (string, string) {
			secret := filepath.Join(t.TempDir(), "transcripts.yaml")
			writeFile(t, secret, "token\n")
			symlink(t, secret, filepath.Join(s.fork, filepath.FromSlash(transcripts)))
			return s.fork, "clinic"
		}, err: layertool.ErrForkFile},
		{name: "context file is a fifo", arrange: func(t *testing.T, s sandbox) (string, string) {
			require.NoError(t, syscall.Mkfifo(filepath.Join(s.fork, "docs", "xpm", "clinic", "map.edits.yaml"), 0o644))
			return s.fork, "clinic"
		}, err: layertool.ErrForkFile},
		{name: "no map", arrange: func(t *testing.T, s sandbox) (string, string) {
			return s.fork, "nothing"
		}, err: fs.ErrNotExist},
		{name: "folder without map", arrange: func(t *testing.T, s sandbox) (string, string) {
			writeFile(t, filepath.Join(s.fork, "docs", "xpm", "draft", "map.md"), "# draft\n")
			return s.fork, "draft"
		}, err: fs.ErrNotExist},
		{name: "no maps folder", arrange: func(t *testing.T, s sandbox) (string, string) {
			bare := filepath.Join(s.projects, "bare")
			writeSchemas(t, bare, "")
			return bare, "clinic"
		}, err: fs.ErrNotExist},
		{name: "file over the limit", cfg: func(c *layertool.Config) { c.MaxFile = 4 }, err: layertool.ErrForkFile},
		{name: "snapshot over the limit", arrange: func(t *testing.T, s sandbox) (string, string) {
			writeFile(t, filepath.Join(s.fork, "docs", "xpm", "clinic", "map.md"), "# m\n")
			return s.fork, "clinic"
		}, cfg: func(c *layertool.Config) { c.MaxSnapshot = 10 }, err: layertool.ErrForkFile},
		{name: "unreadable map folder", arrange: func(t *testing.T, s sandbox) (string, string) {
			folder := filepath.Join(s.fork, "docs", "xpm", "clinic")
			require.NoError(t, os.Chmod(folder, 0o300))
			t.Cleanup(func() { require.NoError(t, os.Chmod(folder, 0o755)) })
			return s.fork, "clinic"
		}, err: fs.ErrPermission},
		{name: "unreadable file", arrange: func(t *testing.T, s sandbox) (string, string) {
			require.NoError(t, os.Chmod(filepath.Join(s.fork, "docs", "xpm", "clinic", "map.yaml"), 0o000))
			return s.fork, "clinic"
		}, err: fs.ErrPermission},
		{name: "no temp directory", cfg: func(c *layertool.Config) { c.TempDir = filepath.Join(c.TempDir, "none") }, err: fs.ErrNotExist},
		{name: "edited schema", arrange: func(t *testing.T, s sandbox) (string, string) {
			path := filepath.Join(s.fork, filepath.FromSlash(schemaPaths[0].fork))
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			writeFile(t, path, string(data)+"\n")
			return s.fork, "clinic"
		}, err: layertool.ErrFormatVersionMismatch},
		{name: "slug with dots", arrange: func(t *testing.T, s sandbox) (string, string) {
			return s.fork, "../clinic"
		}, err: layertool.ErrInvalidSlug},
		{name: "slug like a flag", arrange: func(t *testing.T, s sandbox) (string, string) {
			return s.fork, "-h"
		}, err: layertool.ErrInvalidSlug},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			record := filepath.Join(t.TempDir(), "call.json")
			s := newSandbox(t, fake{Stdout: "[]", Record: record})
			fork, slug := s.fork, "clinic"
			if tc.arrange != nil {
				fork, slug = tc.arrange(t, s)
			}
			if tc.cfg != nil {
				tc.cfg(&s.cfg)
			}
			findings, files, err := s.tool(t).Check(t.Context(), fork, slug, []string{"docs/xpm/clinic/map.yaml", transcripts})
			require.Nil(t, files)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
			}
			require.ErrorContains(t, err, tc.words)
			require.Nil(t, findings)
			require.NoFileExists(t, record, "the utility does not run")
			require.Empty(t, s.snapshots(t))
		})
	}
}

// New: папка проектов — абсолютный путь, который есть, и не корень; папка снимков — абсолютный путь; таймаут и
// пределы — больше нуля; manifest.json копии — строго по форме, с тегом и форматами.
func TestNew(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		cfg   func(t *testing.T, c *layertool.Config)
		words string
	}{
		{name: "relative projects", cfg: func(t *testing.T, c *layertool.Config) { c.ProjectsDir = "projects" }, words: "not an absolute path"},
		{name: "no projects", cfg: func(t *testing.T, c *layertool.Config) { c.ProjectsDir = filepath.Join(c.ProjectsDir, "none") }, words: "projects directory"},
		{name: "projects at the root", cfg: func(t *testing.T, c *layertool.Config) { c.ProjectsDir = "/" }, words: "file system root"},
		{name: "relative temp directory", cfg: func(t *testing.T, c *layertool.Config) { c.TempDir = "tmp" }, words: "temp directory"},
		{name: "negative timeout", cfg: func(t *testing.T, c *layertool.Config) { c.Timeout = -time.Second }, words: "must be positive"},
		{name: "negative stdout limit", cfg: func(t *testing.T, c *layertool.Config) { c.MaxStdout = -1 }, words: "must be positive"},
		{name: "negative stderr limit", cfg: func(t *testing.T, c *layertool.Config) { c.MaxStderr = -1 }, words: "must be positive"},
		{name: "negative file limit", cfg: func(t *testing.T, c *layertool.Config) { c.MaxFile = -1 }, words: "must be positive"},
		{name: "negative snapshot limit", cfg: func(t *testing.T, c *layertool.Config) { c.MaxSnapshot = -1 }, words: "must be positive"},
		{name: "no manifest", cfg: func(t *testing.T, c *layertool.Config) { c.ToolsDir = t.TempDir() }, words: "manifest"},
		{name: "manifest not json", cfg: func(t *testing.T, c *layertool.Config) {
			writeFile(t, filepath.Join(c.ToolsDir, "manifest.json"), "{")
		}, words: "manifest"},
		{name: "manifest unknown field", cfg: func(t *testing.T, c *layertool.Config) {
			writeFile(t, filepath.Join(c.ToolsDir, "manifest.json"), `{"tag": "v1.0.0", "extra": 1}`)
		}, words: "extra"},
		{name: "manifest without formats", cfg: func(t *testing.T, c *layertool.Config) {
			writeFile(t, filepath.Join(c.ToolsDir, "manifest.json"), `{"tag": "v1.0.0"}`)
		}, words: "no tag or formats"},
		{name: "manifest without tag", cfg: func(t *testing.T, c *layertool.Config) {
			writeFile(t, filepath.Join(c.ToolsDir, "manifest.json"), `{"formats": {"xpm": {"version": 4}}}`)
		}, words: "no tag or formats"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newSandbox(t, fake{})
			tc.cfg(t, &s.cfg)
			tool, err := layertool.New(s.cfg)
			require.Nil(t, tool)
			require.ErrorContains(t, err, tc.words)
		})
	}
}

// Значения образа — по нулям Config: утилита в /opt/layer-tools, Python — /usr/bin/python3, снимки — во временной
// папке системы, таймаут и пределы — свои; тег — из manifest.json.
func TestNew_Defaults(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	tool, err := layertool.New(layertool.Config{ProjectsDir: s.projects, ToolsDir: s.tools})
	require.NoError(t, err)
	require.Equal(t, layertool.Config{
		ProjectsDir: s.projects, ToolsDir: s.tools, Python: "/usr/bin/python3", TempDir: os.TempDir(),
		Timeout: 30 * time.Second, MaxStdout: 8 << 20, MaxStderr: 64 << 10, MaxFile: 4 << 20, MaxSnapshot: 32 << 20,
		Log: logkit.Nop(),
	}, tool.Config())
	var manifest struct{ Tag string }
	require.NoError(t, json.Unmarshal(realManifest(t), &manifest))
	require.Equal(t, manifest.Tag, tool.Tag())

	_, err = layertool.New(layertool.Config{ProjectsDir: s.projects})
	if _, statErr := os.Stat("/opt/layer-tools/manifest.json"); statErr != nil {
		require.ErrorContains(t, err, "/opt/layer-tools", "the utility of the image is in /opt/layer-tools")
	}
}
