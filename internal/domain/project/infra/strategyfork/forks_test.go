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

// guideManifest — опись: stit-core с описанием и картой по умолчанию, клиника — с картой только для чтения и правимой,
// проект без карт.
const guideManifest = `{"projects": [
	{"org": "stit-core", "name": "stit-core", "description": "Путь проекта", "maps": [
		{"slug": "kak-rabotat", "access": "editable", "default": true, "source": "тест"}
	]},
	{"org": "clinic", "name": "Сеть клиник", "maps": [
		{"slug": "zapis-k-vrachu", "access": "read-only", "source": "тест"},
		{"slug": "dozvon-v-kliniku", "access": "editable", "source": "тест"}
	]},
	{"org": "empty", "name": "Пусто", "maps": []}
]}`

// imageFindings — файл находок карты образа.
var imageFindings = []byte("context: 1\nmap: xpm:map:zapis-k-vrachu\nfindings: []\n")

// fixture — файл учебного форка репо.
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repo, "test", "fixtures", "strategy", filepath.FromSlash(name)))
	require.NoError(t, err)
	return data
}

// image — опись manifest во временной папке: у карт описи — map.yaml учебного форка, у kak-rabotat — и map.md с
// prep.yaml, у zapis-k-vrachu — и файл находок.
func image(t *testing.T, manifest string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o600))
	for _, m := range []string{"stit-core/kak-rabotat", "clinic/zapis-k-vrachu", "clinic/dozvon-v-kliniku"} {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "maps", m), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "maps", m, "map.yaml"), fixture(t, "docs/xpm/zapis-k-vrachu/map.yaml"), 0o600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "maps", "clinic", "zapis-k-vrachu", "map.findings.yaml"), imageFindings, 0o600))
	guide := filepath.Join(dir, "maps", "stit-core", "kak-rabotat")
	require.NoError(t, os.WriteFile(filepath.Join(guide, "prep.yaml"), fixture(t, ".claude/skills/entrypoint/state/xpm/zapis-k-vrachu/prep.yaml"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(guide, "map.md"), fixture(t, "docs/xpm/zapis-k-vrachu/map.md"), 0o600))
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

// Опись — встроенные проекты с картами по порядку, у каждого — своя папка в папке данных, проект без карт не в счёт;
// Place кладёт в папку проекта схемы слоя образа и файлы его карт без файла слоя на диске: правка человека в лежащей
// карте остаётся, схемы возвращаются к образу; организации вне описи — отказ. Путь папки встроенного проекта читает её
// утилита, подключить его нельзя.
func TestForks_Builtin(t *testing.T) {
	t.Parallel()
	appData := t.TempDir()
	f := newForks(t, projectsDir(t), appData, image(t, guideManifest))
	root, clinic := filepath.Join(appData, "projects", "stit-core"), filepath.Join(appData, "projects", "clinic")
	require.Equal(t, project.BuiltinCatalog{Projects: []project.BuiltinProject{
		{Org: "stit-core", Name: "stit-core", Description: "Путь проекта", Root: root, Maps: []project.BuiltinMap{
			{Slug: "kak-rabotat", Access: project.AccessEditable, Default: true},
		}},
		{Org: "clinic", Name: "Сеть клиник", Root: clinic, Maps: []project.BuiltinMap{
			{Slug: "zapis-k-vrachu", Access: project.AccessReadOnly},
			{Slug: "dozvon-v-kliniku", Access: project.AccessEditable},
		}},
	}}, f.Catalog())
	guide := []project.MapFile{
		{Name: "docs/xpm/kak-rabotat/map.yaml", Data: fixture(t, "docs/xpm/zapis-k-vrachu/map.yaml")},
		{Name: "docs/xpm/kak-rabotat/map.md", Data: fixture(t, "docs/xpm/zapis-k-vrachu/map.md")},
		{Name: ".claude/skills/entrypoint/state/xpm/kak-rabotat/prep.yaml", Data: fixture(t, ".claude/skills/entrypoint/state/xpm/zapis-k-vrachu/prep.yaml")},
	}
	require.Equal(t, guide, f.Image("stit-core", "kak-rabotat"))
	f.Image("stit-core", "kak-rabotat")[0].Name = "changed"
	require.Equal(t, guide, f.Image("stit-core", "kak-rabotat"), "the image is a copy")
	require.Equal(t, []project.MapFile{
		{Name: "docs/xpm/zapis-k-vrachu/map.yaml", Data: fixture(t, "docs/xpm/zapis-k-vrachu/map.yaml")},
		{Name: "docs/xpm/zapis-k-vrachu/map.findings.yaml", Data: imageFindings},
	}, f.Image("clinic", "zapis-k-vrachu"), "only the files the image has")
	require.Nil(t, f.Image("clinic", "old-map"), "a map out of the manifest has no image")
	ctx := context.Background()

	require.NoError(t, f.Place(ctx, "stit-core", []string{"kak-rabotat"}))
	files, err := f.ReadMap(ctx, root, "kak-rabotat")
	require.NoError(t, err)
	require.Equal(t, fixture(t, "docs/xpm/zapis-k-vrachu/map.yaml"), files[0].Data)
	folder, err := f.ReadFolder(ctx, root, "kak-rabotat")
	require.NoError(t, err)
	require.Equal(t, fixture(t, "docs/xpm/zapis-k-vrachu/map.md"), folder[1].Data)
	require.Equal(t, fixture(t, ".claude/skills/entrypoint/state/xpm/zapis-k-vrachu/prep.yaml"), files[5].Data)
	require.Equal(t, fixture(t, "docs/xpm/zapis-k-vrachu/map.md"), read(t, filepath.Join(root, "docs", "xpm", "kak-rabotat", "map.md")))
	schema := filepath.Join(root, ".claude", "skills", "xpm-deep-dive", "schemas", "map.schema.json")
	require.Equal(t, fixture(t, ".claude/skills/xpm-deep-dive/schemas/map.schema.json"), read(t, schema))
	_, err = os.Stat(filepath.Join(clinic, "docs"))
	require.ErrorIs(t, err, os.ErrNotExist, "the maps of a project go to its own folder")

	edited := append(fixture(t, "docs/xpm/zapis-k-vrachu/map.yaml"), "# правка человека\n"...)
	require.NoError(t, os.WriteFile(filepath.Join(root, "docs", "xpm", "kak-rabotat", "map.yaml"), edited, 0o600))
	require.NoError(t, os.WriteFile(schema, []byte("{}"), 0o600))
	require.NoError(t, f.Place(ctx, "stit-core", []string{"kak-rabotat"}))
	require.Equal(t, edited, read(t, filepath.Join(root, "docs", "xpm", "kak-rabotat", "map.yaml")))
	require.Equal(t, fixture(t, ".claude/skills/xpm-deep-dive/schemas/map.schema.json"), read(t, schema))
	require.NoError(t, f.Place(ctx, "clinic", []string{"zapis-k-vrachu", "dozvon-v-kliniku"}))
	_, err = os.Stat(filepath.Join(clinic, ".claude", "skills", "entrypoint", "state", "xpm", "zapis-k-vrachu", "prep.yaml"))
	require.ErrorIs(t, err, os.ErrNotExist, "a map without prep.yaml in the manifest gets none")
	_, err = os.Stat(filepath.Join(clinic, "docs", "xpm", "zapis-k-vrachu", "map.md"))
	require.ErrorIs(t, err, os.ErrNotExist, "a map without map.md in the manifest gets none")
	require.Equal(t, imageFindings, read(t, filepath.Join(clinic, "docs", "xpm", "zapis-k-vrachu", "map.findings.yaml")),
		"the findings file of the image goes to the folder")
	require.ErrorContains(t, f.Place(ctx, "empty", nil), `organization "empty" is not in the manifest`)

	slugs, err := f.Maps(ctx, clinic)
	require.NoError(t, err)
	require.Equal(t, []string{"dozvon-v-kliniku", "zapis-k-vrachu"}, slugs)
	note := project.MapFile{Name: "docs/xpm/zapis-k-vrachu/map.changes.yaml", Data: []byte("changes: []\n")}
	require.NoError(t, f.Write(ctx, clinic, []project.MapFile{note}, []project.Fingerprint{{Name: note.Name}}))
	require.Equal(t, note.Data, read(t, filepath.Join(clinic, "docs", "xpm", "zapis-k-vrachu", "map.changes.yaml")))
	require.NoError(t, f.Sweep(ctx, clinic, []string{note.Name}, time.Now()))
	require.Equal(t, project.FilesWriteOpen, f.WriteAccess(ctx, clinic, "zapis-k-vrachu"), "the builtin folder is checked by its own fork")
	_, err = f.Inspect(ctx, root)
	require.ErrorIs(t, err, project.ErrOutsideProjects)
}

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	require.NoError(t, err)
	return data
}

// Без папки данных и с описью без карт встроенных проектов нет; папку данных не создать — опись есть, Place — отказ с
// причиной.
func TestForks_NoBuiltin(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	none := newForks(t, projectsDir(t), "", "")
	require.Equal(t, project.BuiltinCatalog{}, none.Catalog())
	require.ErrorIs(t, none.Place(ctx, "stit-core", nil), project.ErrStrategyUnavailable)
	empty := newForks(t, projectsDir(t), t.TempDir(), image(t, `{"projects": [{"org": "stit-core", "name": "stit-core", "maps": []}]}`))
	require.Equal(t, project.BuiltinCatalog{}, empty.Catalog())
	require.ErrorIs(t, empty.Place(ctx, "stit-core", nil), project.ErrStrategyUnavailable)

	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	blocked := newForks(t, projectsDir(t), file, image(t, guideManifest))
	require.Equal(t, filepath.Join(file, "projects", "clinic"), blocked.Catalog().Projects[1].Root)
	err := blocked.Place(ctx, "clinic", []string{"zapis-k-vrachu"})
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
		{"unknown field", `{"projects": [], "extra": 1}`, "", nil, "unknown field"},
		{"slug not kebab-case", strings.Replace(valid, `"zapis-k-vrachu"`, `"Zapis"`, 1), "", nil, `map "Zapis"`},
		{"slug repeated in a project", strings.Replace(valid, `"dozvon-v-kliniku"`, `"zapis-k-vrachu"`, 1), "", nil, `map "zapis-k-vrachu"`},
		{"access unknown", strings.Replace(valid, `"editable"`, `"write"`, 1), "", nil, `map "kak-rabotat"`},
		{"organization not kebab-case", strings.Replace(valid, `"org": "stit-core"`, `"org": "stit core"`, 1), "", nil, `project "stit core"`},
		{"organization repeated", strings.Replace(valid, `"org": "clinic"`, `"org": "stit-core"`, 1), "", nil, `project "stit-core"`},
		{"no name", strings.Replace(valid, `"name": "Сеть клиник"`, `"name": ""`, 1), "", nil, `project "clinic"`},
		{"description over the limit", strings.Replace(valid, `"Путь проекта"`, `"`+strings.Repeat("я", 161)+`"`, 1), "", nil, `project "stit-core": project: invalid description`},
		{"two default maps", strings.Replace(valid, `"read-only"`, `"read-only", "default": true`, 1), "", nil, "several default maps"},
		{"no map file", valid, "", func(t *testing.T, dir string, _ *layertool.Config) {
			require.NoError(t, os.Remove(filepath.Join(dir, "maps", "clinic", "zapis-k-vrachu", "map.yaml")))
		}, "map clinic/zapis-k-vrachu"},
		{"prep not a file", valid, "", func(t *testing.T, dir string, _ *layertool.Config) {
			require.NoError(t, os.Mkdir(filepath.Join(dir, "maps", "clinic", "zapis-k-vrachu", "prep.yaml"), 0o750))
		}, "map clinic/zapis-k-vrachu"},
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
		require.ErrorContains(t, f.Place(ctx, "stit-core", nil), "builtin project: layertool: context schema")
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
			name := filepath.Join(f.Catalog().Projects[0].Root, filepath.FromSlash(tc.path))
			require.NoError(t, os.MkdirAll(filepath.Dir(name), 0o750))
			require.NoError(t, os.WriteFile(name, nil, 0o600))
			require.ErrorIs(t, f.Place(ctx, "stit-core", []string{"kak-rabotat"}), tc.want)
		})
	}
	t.Run("folder not writable", func(t *testing.T) {
		t.Parallel()
		f := newForks(t, projectsDir(t), t.TempDir(), image(t, guideManifest))
		docs := filepath.Join(f.Catalog().Projects[0].Root, "docs")
		require.NoError(t, os.Mkdir(docs, 0o500))
		t.Cleanup(func() { require.NoError(t, os.Chmod(docs, 0o750)) })
		require.ErrorIs(t, f.Place(ctx, "stit-core", []string{"kak-rabotat"}), project.ErrStrategyUnavailable)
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
	_, err = f.Rules(ctx, "/projects/acme")
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
	_, err = f.MergeFindings(ctx, "/projects/acme", "clinic", nil, nil, nil)
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
	require.ErrorIs(t, f.Write(ctx, "/projects/acme", nil, nil), project.ErrStrategyUnavailable)
	require.ErrorIs(t, f.Sweep(ctx, "/projects/acme", nil, time.Time{}), project.ErrStrategyUnavailable)
	require.Equal(t, project.FilesWriteUnavailable, f.WriteAccess(ctx, "/projects/acme", "clinic"))

	projects := projectsDir(t)
	with := newForks(t, projects, t.TempDir(), image(t, guideManifest))
	slugs, err := with.Maps(ctx, filepath.Join(projects, "strategy"))
	require.NoError(t, err)
	require.Equal(t, []string{"zapis-k-vrachu"}, slugs)
}

// Опись репо — по форме: образ с ней стартует и кладёт карты каждого встроенного проекта в его папку; первым идёт
// stit-core с картой по умолчанию.
func TestForks_RepoManifest(t *testing.T) {
	t.Parallel()
	f, err := strategyfork.NewForks(nil, strategyfork.BuiltinConfig{AppDataDir: t.TempDir(), Dir: filepath.Join(repo, "builtin")}, toolsConfig(t))
	require.NoError(t, err)
	orgs := []string{}
	for _, bp := range f.Catalog().Projects {
		orgs = append(orgs, bp.Org)
		slugs := []string{}
		for _, m := range bp.Maps {
			slugs = append(slugs, m.Slug)
		}
		require.NoError(t, f.Place(context.Background(), bp.Org, slugs))
		for _, slug := range slugs {
			_, err := os.Stat(filepath.Join(bp.Root, "docs", "xpm", slug, "map.yaml"))
			require.NoError(t, err, slug)
		}
	}
	require.Equal(t, []string{"stit-core", "clinic"}, orgs)
	require.Equal(t, project.BuiltinMap{Slug: "kak-rabotat", Access: project.AccessEditable, Default: true}, f.Catalog().Projects[0].Maps[0])
}
