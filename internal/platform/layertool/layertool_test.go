package layertool_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

// fake — поведение подставной утилиты: тестовый бинарь, запущенный как «python -I -B <скрипт> …», читает его из файла
// скрипта — окружение утилиты задаёт Check, через него не передать.
type fake struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
	Repeat int    `json:"repeat"`
	Exit   int    `json:"exit"`
	Sleep  int    `json:"sleep_ms"`
	Record string `json:"record"`
}

// call — что подставная утилита получила: аргументы, окружение и рабочую папку.
type call struct {
	Args []string `json:"args"`
	Env  []string `json:"env"`
	Dir  string   `json:"dir"`
}

func TestMain(m *testing.M) {
	if len(os.Args) > 3 && os.Args[1] == "-I" && os.Args[2] == "-B" {
		// syscall.Exit — мимо хуков выхода: бинарь с покрытием без GOCOVERDIR написал бы в stderr утилиты своё.
		syscall.Exit(runFake(os.Args[3]))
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
	if f.Record != "" {
		dir, _ := os.Getwd()
		rec, err := json.Marshal(call{Args: os.Args[1:], Env: os.Environ(), Dir: dir})
		if err != nil || os.WriteFile(f.Record, rec, 0o600) != nil {
			return 3
		}
	}
	time.Sleep(time.Duration(f.Sleep) * time.Millisecond)
	os.Stdout.WriteString(strings.Repeat(f.Stdout, max(f.Repeat, 1)))
	os.Stderr.WriteString(f.Stderr)
	return f.Exit
}

// sandbox — папка проектов с форком и картой clinic и копия утилиты, чей скрипт — поведение подставной утилиты.
type sandbox struct {
	projects, fork, tools string
	cfg                   layertool.Config
}

func newSandbox(t *testing.T, f fake) sandbox {
	t.Helper()
	projects := t.TempDir()
	fork := filepath.Join(projects, "strategy")
	writeFile(t, filepath.Join(fork, "docs", "xpm", "clinic", "map.yaml"), "xpm: 4\n")
	tools := t.TempDir()
	writeFile(t, filepath.Join(tools, "manifest.json"), string(realManifest(t)))
	spec, err := json.Marshal(f)
	require.NoError(t, err)
	writeFile(t, filepath.Join(tools, "xpm-deep-dive", "scripts", "xpm.py"), string(spec))
	self, err := os.Executable()
	require.NoError(t, err)
	return sandbox{
		projects: projects, fork: fork, tools: tools,
		cfg: layertool.Config{ProjectsDir: projects, ToolsDir: tools, Python: self, Timeout: 30 * time.Second},
	}
}

func (s sandbox) tool(t *testing.T) *layertool.Tool {
	t.Helper()
	tool, err := layertool.New(s.cfg)
	require.NoError(t, err)
	return tool
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(data), 0o644))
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

// Check зовёт утилиту без shell: Python -I -B, скрипт копии, check --json по карте форка, рабочая папка — форк,
// окружение — только своё (секреты и PATH сервиса утилита не видит); вывод — находки эталона check --json примера.
func TestCheck_RunsUtility(t *testing.T) {
	t.Parallel()
	record := filepath.Join(t.TempDir(), "call.json")
	s := newSandbox(t, fake{Stdout: reference(t, "clinic-check.json"), Record: record})

	findings, err := s.tool(t).Check(t.Context(), s.fork, "clinic")
	require.NoError(t, err)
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
	fork, err := filepath.EvalSymlinks(s.fork)
	require.NoError(t, err)
	script := filepath.Join(s.tools, "xpm-deep-dive", "scripts", "xpm.py")
	require.Equal(t, []string{
		"-I", "-B", script, "check", "--json", "--repo", fork,
		filepath.Join(fork, "docs", "xpm", "clinic", "map.yaml"),
	}, got.Args)
	require.Equal(t, []string{"HOME=/tmp", "LANG=C.UTF-8", "XPM_NOVENV=1", "CONTEXT_NOVENV=1"}, got.Env)
	require.Equal(t, fork, got.Dir)
}

// Код 1 — находки вместе с ErrLayerCheckFailed; код 2, вывод не по форме, предел вывода, таймаут и утилита, которая
// не запустилась, — ErrLayerUtilityFailed.
func TestCheck_Outcomes(t *testing.T) {
	t.Parallel()
	errorFinding := `[{"map": "clinic", "code": "XPM-S03", "severity": "error", "message": "ссылка", "node": "3",` +
		` "link": null, "ref": "xpm:point:clinic/3", "field": null, "file": "map.yaml", "item": null}]`
	for _, tc := range []struct {
		name     string
		fake     fake
		cfg      func(*layertool.Config)
		findings int
		err      error
		words    string
	}{
		{name: "error findings", fake: fake{Stdout: errorFinding, Exit: 1}, findings: 1, err: layertool.ErrLayerCheckFailed},
		{name: "no findings", fake: fake{Stdout: "[]\n"}},
		{name: "usage error", fake: fake{Stdout: "[]", Stderr: "xpm.py: карта не найдена\n", Exit: 2}, err: layertool.ErrLayerUtilityFailed, words: "exit 2: xpm.py: карта не найдена"},
		{name: "not json", fake: fake{Stdout: "ok"}, err: layertool.ErrLayerUtilityFailed, words: "output:"},
		{name: "null", fake: fake{Stdout: "null"}, err: layertool.ErrLayerUtilityFailed, words: "not one list"},
		{name: "two lists", fake: fake{Stdout: "[] []"}, err: layertool.ErrLayerUtilityFailed, words: "not one list"},
		{name: "unknown field", fake: fake{Stdout: `[{"code": "XPM-S01", "severity": "info", "extra": 1}]`}, err: layertool.ErrLayerUtilityFailed, words: "extra"},
		{name: "unknown severity", fake: fake{Stdout: `[{"code": "XPM-S01", "severity": "fatal"}]`}, err: layertool.ErrLayerUtilityFailed, words: `severity "fatal"`},
		{name: "stdout over the limit", fake: fake{Stdout: "[]", Repeat: 9}, cfg: func(c *layertool.Config) { c.MaxStdout = 17 }, err: layertool.ErrLayerUtilityFailed, words: "over the limit"},
		{name: "stdout at the limit", fake: fake{Stdout: "[]", Stderr: "x"}, cfg: func(c *layertool.Config) { c.MaxStdout, c.MaxStderr = 2, 1 }},
		{name: "stderr over the limit", fake: fake{Stdout: "[]", Stderr: "xx"}, cfg: func(c *layertool.Config) { c.MaxStderr = 1 }, err: layertool.ErrLayerUtilityFailed, words: "over the limit"},
		{name: "timeout", fake: fake{Stdout: "[]", Sleep: 10_000}, cfg: func(c *layertool.Config) { c.Timeout = 100 * time.Millisecond }, err: context.DeadlineExceeded},
		{name: "no python", cfg: func(c *layertool.Config) { c.Python = filepath.Join(c.ToolsDir, "python3") }, err: fs.ErrNotExist},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newSandbox(t, tc.fake)
			if tc.cfg != nil {
				tc.cfg(&s.cfg)
			}
			started := time.Now()
			findings, err := s.tool(t).Check(t.Context(), s.fork, "clinic")
			require.Less(t, time.Since(started), 10*time.Second, "a timeout stops the utility, not waits for it")
			require.Len(t, findings, tc.findings)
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

// Путь форка и карты — только внутри папки проектов: снаружи, по ссылке наружу и ссылкой карты на чужой файл —
// ErrOutsideProjects, slug не по образцу — ErrInvalidSlug, карты нет — fs.ErrNotExist; утилиту ни один не зовёт.
func TestCheck_Paths(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		arrange func(t *testing.T, s sandbox) (fork, slug string)
		err     error
	}{
		{name: "fork outside", arrange: func(t *testing.T, s sandbox) (string, string) {
			outside := filepath.Join(t.TempDir(), "strategy")
			writeFile(t, filepath.Join(outside, "docs", "xpm", "clinic", "map.yaml"), "xpm: 4\n")
			return outside, "clinic"
		}, err: layertool.ErrOutsideProjects},
		{name: "fork link outside", arrange: func(t *testing.T, s sandbox) (string, string) {
			outside := t.TempDir()
			writeFile(t, filepath.Join(outside, "docs", "xpm", "clinic", "map.yaml"), "xpm: 4\n")
			link := filepath.Join(s.projects, "link")
			require.NoError(t, os.Symlink(outside, link))
			return link, "clinic"
		}, err: layertool.ErrOutsideProjects},
		{name: "projects directory itself", arrange: func(t *testing.T, s sandbox) (string, string) {
			return s.projects, "clinic"
		}, err: layertool.ErrOutsideProjects},
		{name: "map link outside", arrange: func(t *testing.T, s sandbox) (string, string) {
			secret := filepath.Join(t.TempDir(), "secret")
			writeFile(t, secret, "token\n")
			mapFile := filepath.Join(s.fork, "docs", "xpm", "leak", "map.yaml")
			require.NoError(t, os.MkdirAll(filepath.Dir(mapFile), 0o755))
			require.NoError(t, os.Symlink(secret, mapFile))
			return s.fork, "leak"
		}, err: layertool.ErrOutsideProjects},
		{name: "no map", arrange: func(t *testing.T, s sandbox) (string, string) {
			return s.fork, "nothing"
		}, err: fs.ErrNotExist},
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
			fork, slug := tc.arrange(t, s)
			findings, err := s.tool(t).Check(t.Context(), fork, slug)
			require.ErrorIs(t, err, tc.err)
			require.Nil(t, findings)
			require.NoFileExists(t, record, "the utility does not run")
		})
	}
}

// New: папка проектов — абсолютный путь, который есть; manifest.json копии — строго по форме, с тегом и форматами.
func TestNew(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		cfg   func(t *testing.T, c *layertool.Config)
		words string
	}{
		{name: "relative projects", cfg: func(t *testing.T, c *layertool.Config) { c.ProjectsDir = "projects" }, words: "not an absolute path"},
		{name: "no projects", cfg: func(t *testing.T, c *layertool.Config) { c.ProjectsDir = filepath.Join(c.ProjectsDir, "none") }, words: "projects directory"},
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

// Значения образа — по нулям Config: утилита в /opt/layer-tools, Python — /usr/bin/python3; тег — из manifest.json.
func TestNew_Defaults(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	tool := s.tool(t)
	var manifest struct{ Tag string }
	require.NoError(t, json.Unmarshal(realManifest(t), &manifest))
	require.Equal(t, manifest.Tag, tool.Tag())

	_, err := layertool.New(layertool.Config{ProjectsDir: s.projects})
	if _, statErr := os.Stat("/opt/layer-tools/manifest.json"); statErr != nil {
		require.ErrorContains(t, err, "/opt/layer-tools", "the utility of the image is in /opt/layer-tools")
	}
}
