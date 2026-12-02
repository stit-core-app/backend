package strategyfork_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/project/infra/strategyfork"
	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

// guideManifest — опись: карта по умолчанию только для чтения и учебная карта.
const guideManifest = `{"org": "stit-core", "name": "Учебный проект", "maps": [
	{"slug": "kak-rabotat", "access": "read-only", "default": true, "source": "тест"},
	{"slug": "zapis-k-vrachu", "access": "editable", "source": "тест"}
]}`

// fixture — файл учебного форка репо.
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repo, "test", "fixtures", "strategy", filepath.FromSlash(name)))
	require.NoError(t, err)
	return data
}

// image — опись manifest во временной папке: у карт описи — map.yaml учебного форка, у kak-rabotat — и map.md с
// prep.yaml.
func image(t *testing.T, manifest string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o600))
	for _, slug := range []string{"kak-rabotat", "zapis-k-vrachu"} {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "maps", slug), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "maps", slug, "map.yaml"), fixture(t, "docs/xpm/clinic/map.yaml"), 0o600))
	}
	prep := fixture(t, ".claude/skills/entrypoint/state/xpm/clinic/prep.yaml")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "maps", "kak-rabotat", "prep.yaml"), prep, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "maps", "kak-rabotat", "map.md"), fixture(t, "docs/xpm/clinic/map.md"), 0o600))
	return dir
}

func toolsConfig(t *testing.T) layertool.Config {
	t.Helper()
	tools, err := filepath.Abs(filepath.Join(repo, "layer-tools"))
	require.NoError(t, err)
	return layertool.Config{ToolsDir: tools}
}

// newForks — форки папки проектов projects и встроенный проект описи dir в папке данных appData.
func newForks(t *testing.T, projects, appData, dir string) *strategyfork.Forks {
	t.Helper()
	cfg := toolsConfig(t)
	cfg.ProjectsDir = projects
	fork, err := strategyfork.New(cfg)
	require.NoError(t, err)
	f, err := strategyfork.NewForks(fork, strategyfork.BuiltinConfig{AppDataDir: appData, Dir: dir}, toolsConfig(t))
	require.NoError(t, err)
	return f
}

// Опись — организация, имя, папка проекта в папке данных и карты по порядку; Place кладёт схемы слоя образа и файлы
// карт без файла слоя на диске: правка человека в лежащей карте остаётся, схемы возвращаются к образу. Путь папки
// встроенного проекта читает её утилита, подключить его нельзя.
func TestForks_Builtin(t *testing.T) {
	t.Parallel()
	appData := t.TempDir()
	f := newForks(t, projectsDir(t), appData, image(t, guideManifest))
	root := filepath.Join(appData, "projects", "stit-core")
	require.Equal(t, project.BuiltinCatalog{
		Org: "stit-core", Name: "Учебный проект", Root: root,
		Maps: []project.BuiltinMap{
			{Slug: "kak-rabotat", Access: project.AccessReadOnly, Default: true},
			{Slug: "zapis-k-vrachu", Access: project.AccessEditable},
		},
	}, f.Catalog())
	ctx := context.Background()

	require.NoError(t, f.Place(ctx, []string{"kak-rabotat"}))
	files, err := f.ReadMap(ctx, root, "kak-rabotat")
	require.NoError(t, err)
	require.Equal(t, fixture(t, "docs/xpm/clinic/map.yaml"), files[0].Data)
	folder, err := f.ReadFolder(ctx, root, "kak-rabotat")
	require.NoError(t, err)
	require.Equal(t, fixture(t, "docs/xpm/clinic/map.md"), folder[1].Data)
	require.Equal(t, fixture(t, ".claude/skills/entrypoint/state/xpm/clinic/prep.yaml"), files[5].Data)
	require.Equal(t, fixture(t, "docs/xpm/clinic/map.md"), read(t, filepath.Join(root, "docs", "xpm", "kak-rabotat", "map.md")))
	schema := filepath.Join(root, ".claude", "skills", "xpm-deep-dive", "schemas", "map.schema.json")
	require.Equal(t, fixture(t, ".claude/skills/xpm-deep-dive/schemas/map.schema.json"), read(t, schema))

	edited := append(fixture(t, "docs/xpm/clinic/map.yaml"), "# правка человека\n"...)
	require.NoError(t, os.WriteFile(filepath.Join(root, "docs", "xpm", "kak-rabotat", "map.yaml"), edited, 0o600))
	require.NoError(t, os.WriteFile(schema, []byte("{}"), 0o600))
	require.NoError(t, f.Place(ctx, []string{"kak-rabotat", "zapis-k-vrachu"}))
	require.Equal(t, edited, read(t, filepath.Join(root, "docs", "xpm", "kak-rabotat", "map.yaml")))
	require.Equal(t, fixture(t, ".claude/skills/xpm-deep-dive/schemas/map.schema.json"), read(t, schema))
	_, err = os.Stat(filepath.Join(root, ".claude", "skills", "entrypoint", "state", "xpm", "zapis-k-vrachu", "prep.yaml"))
	require.ErrorIs(t, err, os.ErrNotExist, "a map without prep.yaml in the manifest gets none")
	_, err = os.Stat(filepath.Join(root, "docs", "xpm", "zapis-k-vrachu", "map.md"))
	require.ErrorIs(t, err, os.ErrNotExist, "a map without map.md in the manifest gets none")

	slugs, err := f.Maps(ctx, root)
	require.NoError(t, err)
	require.Equal(t, []string{"kak-rabotat", "zapis-k-vrachu"}, slugs)
	note := project.MapFile{Name: "docs/xpm/zapis-k-vrachu/map.changes.yaml", Data: []byte("changes: []\n")}
	require.NoError(t, f.Write(ctx, root, []project.MapFile{note}, []project.Fingerprint{{Name: note.Name}}))
	require.Equal(t, note.Data, read(t, filepath.Join(root, "docs", "xpm", "zapis-k-vrachu", "map.changes.yaml")))
	require.NoError(t, f.Sweep(ctx, root, []string{note.Name}, time.Now()))
	_, err = f.Inspect(ctx, root)
	require.ErrorIs(t, err, project.ErrOutsideProjects)
}

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	require.NoError(t, err)
	return data
}

// Без папки данных и с описью без карт встроенного проекта нет; папку данных не создать — опись есть, Place — отказ с
// причиной.
func TestForks_NoBuiltin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	none := newForks(t, projectsDir(t), "", "")
	require.Equal(t, project.BuiltinCatalog{}, none.Catalog())
	require.ErrorIs(t, none.Place(ctx, nil), project.ErrStrategyUnavailable)

	empty := newForks(t, projectsDir(t), t.TempDir(), image(t, `{"org": "stit-core", "name": "Учебный проект", "maps": []}`))
	require.Equal(t, project.BuiltinCatalog{Org: "stit-core", Name: "Учебный проект", Maps: []project.BuiltinMap{}}, empty.Catalog())

	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	blocked := newForks(t, projectsDir(t), file, image(t, guideManifest))
	require.Equal(t, filepath.Join(file, "projects", "stit-core"), blocked.Catalog().Root)
	err := blocked.Place(ctx, []string{"kak-rabotat"})
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
	require.ErrorContains(t, err, "not a directory")
}

// Путь папки данных не абсолютный, опись не читается или не по форме, нет файла слоя карты описи, утилита не годится —
// ошибка старта.
func TestNewForks_Refused(t *testing.T) {
	t.Parallel()
	valid := strings.ReplaceAll(guideManifest, "\n", "")
	tests := []struct {
		name, manifest, appData string
		change                  func(t *testing.T, dir string, tools *layertool.Config)
		want                    string
	}{
		{"relative data folder", valid, "data", nil, `APP_DATA_DIR "data" is not an absolute path`},
		{"no manifest", "", "", func(t *testing.T, dir string, _ *layertool.Config) {
			require.NoError(t, os.Remove(filepath.Join(dir, "manifest.json")))
		}, "manifest"},
		{"not JSON", "{", "", nil, "unexpected EOF"},
		{"unknown field", `{"org": "stit-core", "name": "Учебный проект", "maps": [], "extra": 1}`, "", nil, "unknown field"},
		{"slug not kebab-case", strings.Replace(valid, `"zapis-k-vrachu"`, `"Zapis"`, 1), "", nil, `map "Zapis"`},
		{"slug repeated", strings.Replace(valid, `"zapis-k-vrachu"`, `"kak-rabotat"`, 1), "", nil, `map "kak-rabotat"`},
		{"access unknown", strings.Replace(valid, `"editable"`, `"write"`, 1), "", nil, `map "zapis-k-vrachu"`},
		{"organization not kebab-case", strings.Replace(valid, `"stit-core"`, `"stit core"`, 1), "", nil, "organization"},
		{"no name", strings.Replace(valid, `"Учебный проект"`, `""`, 1), "", nil, "no name"},
		{"two default maps", strings.Replace(valid, `"editable"`, `"editable", "default": true`, 1), "", nil, "several default maps"},
		{"no map file", valid, "", func(t *testing.T, dir string, _ *layertool.Config) {
			require.NoError(t, os.Remove(filepath.Join(dir, "maps", "zapis-k-vrachu", "map.yaml")))
		}, "map zapis-k-vrachu"},
		{"prep not a file", valid, "", func(t *testing.T, dir string, _ *layertool.Config) {
			require.NoError(t, os.Mkdir(filepath.Join(dir, "maps", "zapis-k-vrachu", "prep.yaml"), 0o750))
		}, "map zapis-k-vrachu"},
		{"no utility", valid, "", func(_ *testing.T, _ string, tools *layertool.Config) { tools.ToolsDir = "/nonexistent" }, "manifest in /nonexistent"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir, tools, appData := image(t, tc.manifest), toolsConfig(t), tc.appData
			if appData == "" {
				appData = t.TempDir()
			}
			if tc.change != nil {
				tc.change(t, dir, &tools)
			}
			_, err := strategyfork.NewForks(nil, strategyfork.BuiltinConfig{AppDataDir: appData, Dir: dir}, tools)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

// Отказы Place: схемы нет в копии утилиты, файл слоя — не обычный файл, на месте папки — файл, папку не создать.
func TestForks_PlaceRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("no schema in the copy", func(t *testing.T) {
		t.Parallel()
		tools := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(tools, "manifest.json"), read(t, filepath.Join(repo, "layer-tools", "manifest.json")), 0o600))
		f, err := strategyfork.NewForks(nil, strategyfork.BuiltinConfig{AppDataDir: t.TempDir(), Dir: image(t, guideManifest)},
			layertool.Config{ToolsDir: tools})
		require.NoError(t, err)
		require.ErrorContains(t, f.Place(ctx, nil), "builtin project: layertool: context schema")
	})
	for _, tc := range []struct {
		name, path string
		want       error
	}{
		{"map file is a folder", "docs/xpm/kak-rabotat/map.yaml/x", project.ErrUnreadableMapFile},
		{"file in place of a folder", ".claude/skills/xpm-deep-dive", project.ErrUnreadableMapFile},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			appData := t.TempDir()
			f := newForks(t, projectsDir(t), appData, image(t, guideManifest))
			name := filepath.Join(f.Catalog().Root, filepath.FromSlash(tc.path))
			require.NoError(t, os.MkdirAll(filepath.Dir(name), 0o750))
			require.NoError(t, os.WriteFile(name, nil, 0o600))
			require.ErrorIs(t, f.Place(ctx, []string{"kak-rabotat"}), tc.want)
		})
	}
	t.Run("folder not writable", func(t *testing.T) {
		t.Parallel()
		f := newForks(t, projectsDir(t), t.TempDir(), image(t, guideManifest))
		docs := filepath.Join(f.Catalog().Root, "docs")
		require.NoError(t, os.Mkdir(docs, 0o500))
		t.Cleanup(func() { require.NoError(t, os.Chmod(docs, 0o750)) })
		require.ErrorIs(t, f.Place(ctx, []string{"kak-rabotat"}), project.ErrStrategyUnavailable)
	})
}

// Пути вне папки встроенного проекта — у форков папки проектов, как без него: без папки проектов — 503.
func TestForks_Projects(t *testing.T) {
	t.Parallel()
	none, err := strategyfork.New(layertool.Config{})
	require.NoError(t, err)
	f, err := strategyfork.NewForks(none, strategyfork.BuiltinConfig{}, layertool.Config{})
	require.NoError(t, err)
	ctx := context.Background()
	_, err = f.Inspect(ctx, "/projects/acme")
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
	_, err = f.Maps(ctx, "/projects/acme")
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
	_, err = f.ReadMap(ctx, "/projects/acme", "clinic")
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
	_, err = f.ReadFolder(ctx, "/projects/acme", "clinic")
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
	_, _, err = f.Check(ctx, "/projects/acme", "clinic")
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
	_, err = f.CheckEdit(ctx, "/projects/acme", "clinic", nil)
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
	_, err = f.Build(ctx, "/projects/acme", "clinic", nil)
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
	require.ErrorIs(t, f.Write(ctx, "/projects/acme", nil, nil), project.ErrStrategyUnavailable)
	require.ErrorIs(t, f.Sweep(ctx, "/projects/acme", nil, time.Time{}), project.ErrStrategyUnavailable)

	projects := projectsDir(t)
	with := newForks(t, projects, t.TempDir(), image(t, guideManifest))
	slugs, err := with.Maps(ctx, filepath.Join(projects, "strategy"))
	require.NoError(t, err)
	require.Equal(t, []string{"clinic"}, slugs)
}

// Опись репо — по форме: образ с ней стартует и кладёт её карты в папку встроенного проекта.
func TestForks_RepoManifest(t *testing.T) {
	t.Parallel()
	f, err := strategyfork.NewForks(nil, strategyfork.BuiltinConfig{AppDataDir: t.TempDir(), Dir: filepath.Join(repo, "builtin")}, toolsConfig(t))
	require.NoError(t, err)
	require.Equal(t, "stit-core", f.Catalog().Org)
	slugs := []string{}
	for _, m := range f.Catalog().Maps {
		slugs = append(slugs, m.Slug)
	}
	require.NoError(t, f.Place(context.Background(), slugs))
	for _, slug := range slugs {
		_, err := os.Stat(filepath.Join(f.Catalog().Root, "docs", "xpm", slug, "map.yaml"))
		require.NoError(t, err, slug)
	}
}
