package strategyfork_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/project/infra/strategyfork"
	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

// utility — поведение подставной утилиты слоя: тестовый бинарь, запущенный как «python -I -B <скрипт> …», читает его
// из файла скрипта.
type utility struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
	Exit   int    `json:"exit"`
	Echo   bool   `json:"echo"`  // находка, чей текст — карта, которую получила утилита
	Build  string `json:"build"` // map.md, который build кладёт рядом с картой
}

func TestMain(m *testing.M) {
	if len(os.Args) > 3 && os.Args[1] == "-I" && os.Args[2] == "-B" {
		script := os.Args[3]
		if script == "-c" && len(os.Args) > 5 {
			script = os.Args[5] // код слияния: первый его аргумент — скрипт помощника
		}
		// syscall.Exit — мимо хуков выхода: бинарь с покрытием написал бы в вывод утилиты своё.
		syscall.Exit(runUtility(script))
	}
	os.Exit(m.Run())
}

func runUtility(script string) int {
	data, err := os.ReadFile(script)
	var u utility
	if err != nil || json.Unmarshal(data, &u) != nil {
		return 3
	}
	out := u.Stdout
	if u.Echo {
		text, err := os.ReadFile(os.Args[len(os.Args)-1])
		if err != nil {
			return 3
		}
		echo, err := json.Marshal([]map[string]string{{"map": "zapis-k-vrachu", "code": "XPM-ECHO", "severity": "info", "message": string(text), "file": "map.yaml"}})
		if err != nil {
			return 3
		}
		out = string(echo)
	}
	if u.Build != "" && os.WriteFile(filepath.Join(filepath.Dir(os.Args[len(os.Args)-1]), "map.md"), []byte(u.Build), 0o600) != nil {
		return 3
	}
	os.Stdout.WriteString(out)
	os.Stderr.WriteString(u.Stderr)
	return u.Exit
}

// checkFork — форк в папке проектов и копия утилиты слоя, чей скрипт — поведение u.
func checkFork(t *testing.T, u utility) (project.StrategyFork, string) {
	t.Helper()
	projects := projectsDir(t)
	tools := t.TempDir()
	require.NoError(t, os.CopyFS(tools, os.DirFS(filepath.Join(repo, "layer-tools"))))
	spec, err := json.Marshal(u)
	require.NoError(t, err)
	for _, script := range []string{
		filepath.Join(tools, "xpm-deep-dive", "scripts", "xpm.py"), filepath.Join(tools, "method-context", "scripts", "context.py"),
	} {
		require.NoError(t, os.Chmod(script, 0o600))
		require.NoError(t, os.WriteFile(script, spec, 0o600))
	}
	self, err := os.Executable()
	require.NoError(t, err)
	f, err := strategyfork.New(layertool.Config{ProjectsDir: projects, ToolsDir: tools, Python: self, TempDir: t.TempDir(), Timeout: 30 * time.Second})
	require.NoError(t, err)
	return f, filepath.Join(projects, "strategy")
}

const finding = `{"map": "zapis-k-vrachu", "code": "XPM-E01", "severity": "%s", "message": "нет узла 9", "file": "docs/xpm/zapis-k-vrachu/map.yaml"}`

// Находки без ошибок — карта годится, находки как есть: адрес элемента и поле — когда утилита их назвала.
func TestCheck(t *testing.T) {
	t.Parallel()
	addressed := `{"map": "zapis-k-vrachu", "code": "XPM-C02", "severity": "info", "message": "имя точки", "file": "map.yaml", ` +
		`"ref": "xpm:point:zapis-k-vrachu/5", "field": "name"}`
	f, fork := checkFork(t, utility{Stdout: "[" + fmt.Sprintf(finding, "warning") + ", " + addressed + "]"})

	got, files, err := f.Check(t.Context(), fork, "zapis-k-vrachu")

	require.NoError(t, err)
	require.Equal(t, []project.Finding{
		{Code: "XPM-E01", Severity: "warning", Message: "нет узла 9", File: "docs/xpm/zapis-k-vrachu/map.yaml"},
		{Code: "XPM-C02", Severity: "info", Message: "имя точки", File: "map.yaml", Ref: "xpm:point:zapis-k-vrachu/5", Field: "name"},
	}, got)
	want, err := f.ReadMap(t.Context(), fork, "zapis-k-vrachu")
	require.NoError(t, err)
	require.Equal(t, want, files, "the map files of the same read as the check, by MapFiles")
}

// Ошибки в карте — находки и ErrLayerCheckFailed; сбой утилиты, формат, папка карты и форк — свои sentinel домена.
func TestCheck_Refused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		utility  utility
		arrange  func(t *testing.T, fork string) (string, string)
		want     error
		findings int
	}{
		{"error findings", utility{Stdout: "[" + fmt.Sprintf(finding, "error") + "]", Exit: 1}, nil, project.ErrLayerCheckFailed, 1},
		{"utility failed", utility{Stdout: "[]", Exit: 2}, nil, project.ErrLayerUtilityFailed, 0},
		{"slug not by the pattern", utility{Stdout: "[]"}, func(_ *testing.T, fork string) (string, string) {
			return fork, "Clinic"
		}, project.ErrInvalidMapFolder, 0},
		{"no such map", utility{Stdout: "[]"}, func(_ *testing.T, fork string) (string, string) {
			return fork, "other"
		}, project.ErrStrategyNotFound, 0},
		{"outside the projects", utility{Stdout: "[]"}, func(t *testing.T, _ string) (string, string) {
			return t.TempDir(), "zapis-k-vrachu"
		}, project.ErrOutsideProjects, 0},
		{"schema edited", utility{Stdout: "[]"}, func(t *testing.T, fork string) (string, string) {
			schema := filepath.Join(fork, ".claude", "skills", "xpm-deep-dive", "schemas", "map.schema.json")
			require.NoError(t, os.WriteFile(schema, []byte(`{"properties": {"xpm": {"const": 4}}}`), 0o600))
			return fork, "zapis-k-vrachu"
		}, project.ErrFormatVersionMismatch, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, fork := checkFork(t, tc.utility)
			path, slug := fork, "zapis-k-vrachu"
			if tc.arrange != nil {
				path, slug = tc.arrange(t, fork)
			}
			got, files, err := f.Check(t.Context(), path, slug)
			require.ErrorIs(t, err, tc.want)
			require.Len(t, got, tc.findings)
			require.Nil(t, files)
		})
	}

	none, err := strategyfork.New(layertool.Config{})
	require.NoError(t, err)
	_, _, err = none.Check(t.Context(), "/projects/strategy", "zapis-k-vrachu")
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
}

// Реестр правил — утилиты слоя образа: код, тяжесть и признак act; сбой утилиты и форк без папки проектов — sentinel
// домена.
func TestRules(t *testing.T) {
	t.Parallel()
	registry := `[{"code": "XPM-C06", "severity": "warning", "stable_severity": null, "act": true, "rule": "метка"}, ` +
		`{"code": "XPM-E01", "severity": "error", "stable_severity": null, "act": false, "rule": "узел"}]`
	f, fork := checkFork(t, utility{Stdout: registry})

	got, err := f.Rules(t.Context(), fork)

	require.NoError(t, err)
	require.Equal(t, []project.Rule{{Code: "XPM-C06", Severity: "warning", Act: true}, {Code: "XPM-E01", Severity: "error"}}, got)
	broken, fork := checkFork(t, utility{Stdout: "[]", Exit: 2})
	_, err = broken.Rules(t.Context(), fork)
	require.ErrorIs(t, err, project.ErrLayerUtilityFailed)
	none, err := strategyfork.New(layertool.Config{})
	require.NoError(t, err)
	_, err = none.Rules(t.Context(), "/projects/strategy")
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
}

// Правка проверяется на снимке с файлами правки: утилита читает карту правки; ошибки — находки и ErrLayerCheckFailed,
// папка не по образцу и форк без папки проектов — свои sentinel домена.
func TestCheckEdit(t *testing.T) {
	t.Parallel()
	f, fork := checkFork(t, utility{Echo: true})
	edited := []project.MapFile{{Name: "docs/xpm/zapis-k-vrachu/map.yaml", Data: []byte("xpm: 4\n# правка\n")}}

	got, err := f.CheckEdit(t.Context(), fork, "zapis-k-vrachu", edited)

	require.NoError(t, err)
	require.Equal(t, []project.Finding{{Code: "XPM-ECHO", Severity: "info", Message: "xpm: 4\n# правка\n", File: "map.yaml"}}, got)

	f, fork = checkFork(t, utility{Stdout: "[" + fmt.Sprintf(finding, "error") + "]", Exit: 1})
	got, err = f.CheckEdit(t.Context(), fork, "zapis-k-vrachu", edited)
	require.ErrorIs(t, err, project.ErrLayerCheckFailed)
	require.Len(t, got, 1)
	_, err = f.CheckEdit(t.Context(), fork, "Clinic", edited)
	require.ErrorIs(t, err, project.ErrInvalidMapFolder)

	none, err := strategyfork.New(layertool.Config{})
	require.NoError(t, err)
	_, err = none.CheckEdit(t.Context(), "/projects/strategy", "zapis-k-vrachu", edited)
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
}

// map.md собирает утилита из файла карты; сбой утилиты, папка не по образцу и форк без папки проектов — свои sentinel
// домена.
func TestBuild(t *testing.T) {
	t.Parallel()
	f, fork := checkFork(t, utility{Build: "# Запись к врачу\n"})

	md, err := f.Build(t.Context(), fork, "zapis-k-vrachu", []byte("xpm: 4\n"))

	require.NoError(t, err)
	require.Equal(t, "# Запись к врачу\n", string(md))
	f, fork = checkFork(t, utility{Exit: 1})
	_, err = f.Build(t.Context(), fork, "zapis-k-vrachu", []byte("xpm: 4\n"))
	require.ErrorIs(t, err, project.ErrLayerUtilityFailed)
	_, err = f.Build(t.Context(), fork, "Clinic", []byte("xpm: 4\n"))
	require.ErrorIs(t, err, project.ErrInvalidMapFolder)

	none, err := strategyfork.New(layertool.Config{})
	require.NoError(t, err)
	_, err = none.Build(t.Context(), "/projects/strategy", "zapis-k-vrachu", nil)
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
}

// Слияние прогона аудита: итог помощника — файл находок и ключи по спискам в типах домена; отказ помощника, сбой
// утилиты, папка не по образцу и форк без папки проектов — свои sentinel домена.
func TestMergeFindings(t *testing.T) {
	t.Parallel()
	out := `{"file": "context: 1\n", "added": [{"code": "XPM-A12", "ref": "xpm:point:zapis-k-vrachu/3", "field": "name"}],
		"updated": [{"code": "U", "ref": "u"}], "removed": [{"code": "R", "ref": "r"}], "report": [{"code": "P", "ref": "p"}],
		"taken": [{"code": "T", "ref": "t"}], "neighbor": [{"code": "N", "ref": "n"}], "lost": [{"code": "L", "ref": "l"}]}`
	f, fork := checkFork(t, utility{Stdout: out})

	got, err := f.MergeFindings(t.Context(), fork, "zapis-k-vrachu", []byte("xpm: 4\n"), nil, []byte("{}"))

	require.NoError(t, err)
	require.Equal(t, &project.MergedFindings{
		File: []byte("context: 1\n"), Added: []project.FindingKey{{Code: "XPM-A12", Ref: "xpm:point:zapis-k-vrachu/3", Field: "name"}},
		Updated: []project.FindingKey{{Code: "U", Ref: "u"}}, Removed: []project.FindingKey{{Code: "R", Ref: "r"}},
		Report: []project.FindingKey{{Code: "P", Ref: "p"}}, Taken: []project.FindingKey{{Code: "T", Ref: "t"}},
		Neighbor: []project.FindingKey{{Code: "N", Ref: "n"}}, Lost: []project.FindingKey{{Code: "L", Ref: "l"}},
	}, got)
	f, fork = checkFork(t, utility{Stdout: "{}", Exit: 2, Stderr: "слияние не идёт:\nлуч check\n"})
	_, err = f.MergeFindings(t.Context(), fork, "zapis-k-vrachu", []byte("xpm: 4\n"), nil, []byte("{}"))
	require.ErrorIs(t, err, project.ErrMergeRefused)
	require.ErrorContains(t, err, "луч check")
	f, fork = checkFork(t, utility{Exit: 1})
	_, err = f.MergeFindings(t.Context(), fork, "zapis-k-vrachu", []byte("xpm: 4\n"), nil, []byte("{}"))
	require.ErrorIs(t, err, project.ErrLayerUtilityFailed)
	_, err = f.MergeFindings(t.Context(), fork, "Clinic", []byte("xpm: 4\n"), nil, []byte("{}"))
	require.ErrorIs(t, err, project.ErrInvalidMapFolder)

	none, err := strategyfork.New(layertool.Config{})
	require.NoError(t, err)
	_, err = none.MergeFindings(t.Context(), "/projects/strategy", "zapis-k-vrachu", nil, nil, nil)
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
}

// Файлы ложатся в форк; форк вне папки проектов и сервис без папки проектов — свои sentinel домена.
func TestWrite(t *testing.T) {
	t.Parallel()
	f, fork := checkFork(t, utility{})

	err := f.Write(t.Context(), fork, []project.MapFile{{Name: "docs/xpm/zapis-k-vrachu/map.md", Data: []byte("# Запись\n")}}, nil)

	require.NoError(t, err)
	data, err := os.ReadFile(filepath.Join(fork, "docs", "xpm", "zapis-k-vrachu", "map.md"))
	require.NoError(t, err)
	require.Equal(t, "# Запись\n", string(data))
	err = f.Write(t.Context(), t.TempDir(), []project.MapFile{{Name: "docs/xpm/zapis-k-vrachu/map.md", Data: []byte("x")}}, nil)
	require.ErrorIs(t, err, project.ErrOutsideProjects)
	err = f.Write(t.Context(), fork, []project.MapFile{{Name: "docs/xpm/zapis-k-vrachu/map.md", Data: []byte("x")}},
		[]project.Fingerprint{{Name: "docs/xpm/zapis-k-vrachu/map.md"}})
	require.ErrorIs(t, err, project.ErrFilesChanged, "the file written above was not there when compared")

	none, err := strategyfork.New(layertool.Config{})
	require.NoError(t, err)
	require.ErrorIs(t, none.Write(t.Context(), "/projects/strategy", nil, nil), project.ErrStrategyUnavailable)
}

// Sweep убирает остаток оборванной записи файла форка, изменённый раньше порога; отказы утилиты — sentinel домена.
func TestSweep(t *testing.T) {
	t.Parallel()
	f, fork := checkFork(t, utility{})
	before := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	temp := filepath.Join(fork, "docs", "xpm", "zapis-k-vrachu", ".map.md.ABCDEFGHIJKLMNOPQRSTUVWXYZ.tmp")
	require.NoError(t, os.WriteFile(temp, []byte("x"), 0o600))
	require.NoError(t, os.Chtimes(temp, before.Add(-time.Hour), before.Add(-time.Hour)))

	require.NoError(t, f.Sweep(t.Context(), fork, []string{"docs/xpm/zapis-k-vrachu/map.md"}, before))

	require.NoFileExists(t, temp)
	err := f.Sweep(t.Context(), t.TempDir(), []string{"docs/xpm/zapis-k-vrachu/map.md"}, before)
	require.ErrorIs(t, err, project.ErrOutsideProjects)
	none, err := strategyfork.New(layertool.Config{})
	require.NoError(t, err)
	require.ErrorIs(t, none.Sweep(t.Context(), "/projects/strategy", nil, before), project.ErrStrategyUnavailable)
}
