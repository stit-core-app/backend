//go:build integration

package module

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/comment"
	"git.stit.tech/stit-core-app/backend/internal/domain/comment/infra/commentsfile"
	commentpg "git.stit.tech/stit-core-app/backend/internal/domain/comment/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	findingpg "git.stit.tech/stit-core-app/backend/internal/domain/finding/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal/infra/changesfile"
	journalpg "git.stit.tech/stit-core-app/backend/internal/domain/journal/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	projectpg "git.stit.tech/stit-core-app/backend/internal/domain/project/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/domain/project/infra/strategyfork"
	"git.stit.tech/stit-core-app/backend/internal/domain/user"
	userpg "git.stit.tech/stit-core-app/backend/internal/domain/user/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/mapfile"
	xpmpg "git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/internal/testkit/repopath"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
	sessionpg "git.stit.tech/stit-core/golibinfra/authnkit/session/pgstore"
	"git.stit.tech/stit-core/golibinfra/clockkit"
	"git.stit.tech/stit-core/golibinfra/testkit"
	"git.stit.tech/stit-core/golibinfra/testkit/logtest"
)

// clinicImage — образ во временной папке: в описи — «Сеть клиник» с правимыми картами по порядку maps (адрес и хвост
// файла слоя этой версии образа), файл слоя каждой — layer с её хвостом.
func clinicImage(t *testing.T, layer []byte, maps ...[2]string) string {
	t.Helper()
	dir := t.TempDir()
	entries := []string{}
	for _, m := range maps {
		entries = append(entries, fmt.Sprintf(`{"slug": %q, "access": "editable", "source": "тест"}`, m[0]))
		folder := filepath.Join(dir, "maps", "clinic", m[0])
		require.NoError(t, os.MkdirAll(folder, 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(folder, "map.yaml"), append(slices.Clone(layer), m[1]...), 0o600))
	}
	manifest := `{"projects": [{"org": "clinic", "name": "Сеть клиник", "maps": [` + strings.Join(entries, ", ") + `]}]}`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o600))
	return dir
}

// utility — поведение подставной утилиты слоя: тестовый бинарь, запущенный как «python -I -B <скрипт> …», читает его
// из файла скрипта; утилита окружения образа в тестах не нужна.
type utility struct {
	Stdout string `json:"stdout"`
	Build  string `json:"build"` // map.md, который build кладёт рядом с картой
}

func TestMain(m *testing.M) {
	if len(os.Args) > 4 && os.Args[1] == "-I" && os.Args[2] == "-B" {
		// syscall.Exit — мимо хуков выхода: бинарь с покрытием написал бы в вывод утилиты своё.
		syscall.Exit(runUtility(os.Args[3], os.Args[4]))
	}
	os.Exit(m.Run())
}

func runUtility(script, command string) int {
	data, err := os.ReadFile(script)
	var u utility
	if err != nil || json.Unmarshal(data, &u) != nil {
		return 3
	}
	if command == "build" && os.WriteFile(filepath.Join(filepath.Dir(os.Args[len(os.Args)-1]), "map.md"), []byte(u.Build), 0o600) != nil {
		return 3
	}
	if _, err := os.Stdout.WriteString(u.Stdout); err != nil {
		return 3
	}
	return 0
}

// fakeTools — копия утилит слоя репо, чей xpm.py — подставная утилита: проверка без находок, build кладёт map.md; и
// Python для неё — тестовый бинарь.
func fakeTools(t *testing.T, repo string) (string, string) {
	t.Helper()
	tools := t.TempDir()
	require.NoError(t, os.CopyFS(tools, os.DirFS(filepath.Join(repo, "layer-tools"))))
	script := filepath.Join(tools, "xpm-deep-dive", "scripts", "xpm.py")
	require.NoError(t, os.Chmod(script, 0o600))
	spec, err := json.Marshal(utility{Stdout: "[]", Build: "# карта\n"})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(script, spec, 0o600))
	self, err := os.Executable()
	require.NoError(t, err)
	return tools, self
}

// faultyFork — форк, у которого запись файлов карты slug отказывает, будто файл сохранили мимо приложения.
type faultyFork struct {
	project.StrategyFork
	slug string
}

func (f *faultyFork) Write(ctx context.Context, strategy string, files []project.MapFile, seen []project.Fingerprint) error {
	if f.slug != "" && len(files) > 0 && strings.HasPrefix(files[0].Name, "docs/xpm/"+f.slug+"/") {
		return fmt.Errorf("%w: %s", project.ErrFilesChanged, f.slug)
	}
	return f.StrategyFork.Write(ctx, strategy, files, seen)
}

// Новый образ встроенного проекта на базе и диске: нетронутая карта, чьи файлы в образе другие, берётся из образа заново;
// правленная остаётся, есть она в описи или нет; лишняя нетронутая уходит из базы — журнал, карта и папка — и с диска
// одной транзакцией: файл не убрать — не убрано ничего, следующий старт убирает её. Файл находок в образе — тоже
// другой файл карты: карта берётся заново, его находки — в базу.
func TestLoadBuiltinProject_NewImage(t *testing.T) {
	t.Parallel()
	pg := testkit.StartPostgres(t, testkit.WithMigrations(sessionpg.Migrations), testkit.WithMigrationsDir(repopath.Migrations()))
	tx := pg.Transactor(t)
	projects, folders := projectpg.NewRepository(pg.DB(t)), projectpg.NewMapFolderRepository(pg.DB(t))
	maps, journals, users := xpmpg.NewRepository(pg.DB(t)), journalpg.NewRepository(pg.DB(t)), userpg.NewRepository(pg.DB(t))
	threads := commentpg.NewRepository(pg.DB(t))
	repo := filepath.Dir(repopath.Migrations())
	layer, err := os.ReadFile(filepath.Join(repo, "test", "fixtures", "strategy", "docs", "xpm", "zapis-k-vrachu", "map.yaml"))
	require.NoError(t, err)
	tools, python := fakeTools(t, repo)
	analyst, err := user.NewUser("analyst@example.com", "hash", "Аналитик", identity.RoleAdmin)
	require.NoError(t, err)
	require.NoError(t, users.Insert(context.Background(), analyst))
	ctx, at, appData := identitytest.Admin(analyst.ID), time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), t.TempDir()
	rec := logtest.Capture()
	start := func(image, fault string) *exchange.Usecase {
		fork, err := strategyfork.New(layertool.Config{ToolsDir: tools, ProjectsDir: t.TempDir(), Python: python})
		require.NoError(t, err)
		forks, err := strategyfork.NewForks(fork, strategyfork.BuiltinConfig{AppDataDir: appData, Dir: image},
			layertool.Config{ToolsDir: tools, Python: python})
		require.NoError(t, err)
		trusted := project.NewTrusted(project.TrustedDeps{
			Projects: projects, Folders: folders, Fork: &faultyFork{StrategyFork: forks, slug: fault}, Builtin: forks, Tx: tx,
		})
		maps2 := newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Maps: maps, Codec: mapfile.New()}))
		journals2 := newJournalsAdapter(journal.NewTrusted(journal.TrustedDeps{Journals: journals, Codec: changesfile.New(), Tx: tx}))
		comments := newCommentsAdapter(comment.NewTrusted(comment.TrustedDeps{Threads: threads, Codec: commentsfile.New(), Tx: tx}))
		return exchange.NewUsecase(exchange.UsecaseDeps{
			Strategy: newProjectAdapter(trusted), Folders: newProjectAdapter(trusted), Builtin: newBuiltinAdapter(trusted),
			Maps: maps2, Journals: journals2, MapRead: maps2, Journal: journals2, Editor: maps2, Planner: maps2, Changes: journals2,
			Comments: comments, Threads: comments, Posts: comments, Findings: findingsOf(pg.DB(t), tx),
			Signatures: newUsersAdapter(user.NewTrusted(user.TrustedDeps{Repo: users})),
			Tx:         tx, Clock: clockkit.NewFixed(at), Policy: exchange.NewPolicy(), Log: rec,
		})
	}

	v1 := clinicImage(t, layer, [2]string{"zapis-k-vrachu", ""}, [2]string{"dozvon-v-kliniku", ""},
		[2]string{"zabor-biomateriala", ""}, [2]string{"analizy", ""})
	uc := start(v1, "")
	require.NoError(t, uc.LoadBuiltinProject(ctx))
	if e, ok := rec.Find(slog.LevelWarn, "built-in map not loaded"); ok {
		require.Failf(t, "a map of the image is not loaded", "%s: %s", e.Str("map"), e.Str("error"))
	}
	clinic, err := projects.GetByOrg(context.Background(), "clinic")
	require.NoError(t, err)
	root := filepath.Join(appData, "projects", "clinic")
	for i, slug := range []string{"dozvon-v-kliniku", "analizy"} {
		_, err := uc.EditMap(ctx, exchange.EditMapInput{
			ProjectID: clinic.ID, Slug: slug, Action: xpm.ActionEdit, Ref: "xpm:point:" + slug + "/1", Field: "name",
			Value: json.RawMessage(strconv.Quote("Правка аналитика")), Seen: &at,
			RequestID: fmt.Sprintf("0193c0a0-1c2d-7e3f-8a4b-5c6d7e8f9d0%d", i),
		})
		require.NoError(t, err, slug)
	}
	before := map[string]*project.MapFolder{}
	for _, slug := range []string{"zapis-k-vrachu", "dozvon-v-kliniku", "zabor-biomateriala", "analizy"} {
		before[slug], err = folders.GetForUpdate(context.Background(), clinic.ID, slug)
		require.NoError(t, err, slug)
	}
	layerOf := func(slug string) []byte {
		data, err := os.ReadFile(filepath.Join(root, "docs", "xpm", slug, "map.yaml"))
		require.NoError(t, err, slug)
		return data
	}
	kept := map[string][]byte{}
	for _, slug := range []string{"dozvon-v-kliniku", "zabor-biomateriala", "analizy"} {
		kept[slug] = layerOf(slug)
	}
	stays := func(slug string, edited bool) {
		f, err := folders.GetForUpdate(context.Background(), clinic.ID, slug)
		require.NoError(t, err, slug)
		require.Equal(t, before[slug].ID, f.ID, "%s keeps its folder", slug)
		m, err := maps.Get(context.Background(), clinic.ID, slug)
		require.NoError(t, err, slug)
		require.Equal(t, edited, strings.Contains(string(m.Source), "Правка аналитика"), "%s keeps its map", slug)
		j, err := journals.Get(context.Background(), clinic.ID, slug)
		require.NoError(t, err, slug)
		require.Equal(t, edited, len(j.Changes) > 0, "%s keeps its journal", slug)
		require.Equal(t, kept[slug], layerOf(slug), "%s keeps its files", slug)
	}

	v2 := clinicImage(t, layer, [2]string{"zapis-k-vrachu", "# образ 2\n"}, [2]string{"dozvon-v-kliniku", "# образ 2\n"})
	require.NoError(t, start(v2, "zabor-biomateriala").LoadBuiltinProject(ctx))

	fresh, err := folders.GetForUpdate(context.Background(), clinic.ID, "zapis-k-vrachu")
	require.NoError(t, err)
	require.NotEqual(t, before["zapis-k-vrachu"].ID, fresh.ID, "the untouched map is taken anew")
	require.Equal(t, "приложение", fresh.Loaded.By)
	require.True(t, at.Equal(fresh.Loaded.At), "loaded by the app at the start")
	m, err := maps.Get(context.Background(), clinic.ID, "zapis-k-vrachu")
	require.NoError(t, err)
	require.True(t, strings.HasSuffix(string(m.Source), "# образ 2\n"), "the map of the new image is in the base")
	require.Equal(t, append(slices.Clone(layer), "# образ 2\n"...), layerOf("zapis-k-vrachu"), "and in the folder")
	stays("dozvon-v-kliniku", true)
	stays("analizy", true)
	stays("zabor-biomateriala", false)

	again := start(v2, "")
	require.NoError(t, again.LoadBuiltinProject(ctx))

	_, err = folders.GetForUpdate(context.Background(), clinic.ID, "zabor-biomateriala")
	require.ErrorIs(t, err, project.ErrNotFound, "the extra untouched map leaves the base")
	_, err = maps.Get(context.Background(), clinic.ID, "zabor-biomateriala")
	require.ErrorIs(t, err, xpm.ErrNotFound)
	_, err = journals.Get(context.Background(), clinic.ID, "zabor-biomateriala")
	require.ErrorIs(t, err, journal.ErrNotFound)
	_, err = os.Stat(filepath.Join(root, "docs", "xpm", "zabor-biomateriala", "map.yaml"))
	require.ErrorIs(t, err, fs.ErrNotExist, "and its files the folder")
	same, err := folders.GetForUpdate(context.Background(), clinic.ID, "zapis-k-vrachu")
	require.NoError(t, err)
	require.Equal(t, fresh.ID, same.ID, "the map of the image is taken once")
	stays("dozvon-v-kliniku", true)
	stays("analizy", true)
	cards, _, err := again.ListMaps(ctx, clinic.ID, paging.Page{Number: 1, Size: 20})
	require.NoError(t, err)
	listed := []string{}
	for _, c := range cards {
		listed = append(listed, c.Summary.Slug)
	}
	require.Equal(t, []string{"zapis-k-vrachu", "dozvon-v-kliniku", "analizy"}, listed, "the maps of the image first, the edited ones stay")

	audit := []byte("context: 1\nmap: xpm:map:zapis-k-vrachu\nfindings:\n- ref: xpm:map:zapis-k-vrachu\n  audit: xpm-audit\n" +
		"  lens: roles\n  code: XPM-S11\n  severity: подсказка\n  title: Вопрос к встрече\n  risk: Карта не закончена\n" +
		"  suggestion: Спросить владельца карты\n  evidence: map.yaml\n  at: '2026-12-03T04:13:16+03:00'\n  state: открыта\n")
	v3 := clinicImage(t, layer, [2]string{"zapis-k-vrachu", "# образ 2\n"}, [2]string{"dozvon-v-kliniku", "# образ 2\n"})
	require.NoError(t, os.WriteFile(filepath.Join(v3, "maps", "clinic", "zapis-k-vrachu", "map.findings.yaml"), audit, 0o600))
	require.NoError(t, start(v3, "").LoadBuiltinProject(ctx))

	found, err := findingpg.NewRepository(pg.DB(t)).List(context.Background(), clinic.ID, "zapis-k-vrachu")
	require.NoError(t, err)
	require.Len(t, found.Findings, 1, "the findings of the image file are in the base")
	require.Equal(t, "XPM-S11", found.Findings[0].Code)
	data, err := os.ReadFile(filepath.Join(root, "docs", "xpm", "zapis-k-vrachu", "map.findings.yaml"))
	require.NoError(t, err)
	require.Equal(t, audit, data, "and the file in the folder")
	stays("dozvon-v-kliniku", true)
}
