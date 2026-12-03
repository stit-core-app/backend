//go:build integration

package module

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/comment"
	"git.stit.tech/stit-core-app/backend/internal/domain/comment/infra/commentsfile"
	commentpg "git.stit.tech/stit-core-app/backend/internal/domain/comment/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal/infra/changesfile"
	journalpg "git.stit.tech/stit-core-app/backend/internal/domain/journal/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	projectpg "git.stit.tech/stit-core-app/backend/internal/domain/project/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/mapfile"
	xpmpg "git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/internal/testkit/repopath"
	sessionpg "git.stit.tech/stit-core/golibinfra/authnkit/session/pgstore"
	"git.stit.tech/stit-core/golibinfra/clockkit"
	"git.stit.tech/stit-core/golibinfra/logkit"
	"git.stit.tech/stit-core/golibinfra/testkit"
)

// memoryFork — форк в памяти: файлы карты clinic по порядку MapFiles, проверка утилитой без находок, map.md — заголовок
// карты, запись файлов — в память.
type memoryFork struct {
	mu     sync.Mutex // запросы правки читают и пишут файлы из своих горутин, порядок им даёт только замок папки в базе
	files  map[string][]byte
	edited [][]project.MapFile // файлы снимков проверки правок по порядку
	refuse bool                // проверка правки находит в карте ошибки
	broken error               // запись кладёт файлы и отказывает с этой ошибкой: запись оборвалась после переименований
	shut   bool                // папка карты закрыта для записи: запись отказывает, файлы не меняются
	found  []project.Finding   // находки проверки карты утилитой
}

func (f *memoryFork) Inspect(_ context.Context, path string) (string, error) { return path, nil }

func (f *memoryFork) Maps(context.Context, string) ([]string, error) { return []string{"clinic"}, nil }

func (f *memoryFork) ReadMap(_ context.Context, _, slug string) ([]project.MapFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []project.MapFile{}
	for _, name := range project.MapFiles(slug) {
		data, ok := f.files[name]
		out = append(out, project.MapFile{Name: name, Data: data, Absent: !ok})
	}
	return out, nil
}

// ReadFolder — файлы папки для показа: у файла в памяти время изменения — одно на все.
func (f *memoryFork) ReadFolder(_ context.Context, _, slug string) ([]project.FolderFile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []project.FolderFile{}
	for _, name := range project.FolderFiles(slug) {
		file := project.FolderFile{MapFile: project.MapFile{Name: name, Absent: true}}
		if data, ok := f.files[name]; ok {
			file = project.FolderFile{MapFile: project.MapFile{Name: name, Data: data}, ModTime: memoryModTime}
		}
		out = append(out, file)
	}
	return out, nil
}

// memoryModTime — время изменения файлов форка в памяти.
var memoryModTime = time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC)

func (f *memoryFork) Check(ctx context.Context, strategy, slug string) ([]project.Finding, []project.MapFile, error) {
	files, err := f.ReadMap(ctx, strategy, slug)
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]project.Finding{}, f.found...), files, err
}

// Rules — реестр правил утилиты: у XPM-C06 признак act.
func (f *memoryFork) Rules(context.Context, string) ([]project.Rule, error) {
	return []project.Rule{{Code: "XPM-C06", Severity: "warning", Act: true}, {Code: "XPM-C02", Severity: "warning"}}, nil
}

func (f *memoryFork) CheckEdit(_ context.Context, _, _ string, edited []project.MapFile) ([]project.Finding, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.edited = append(f.edited, edited)
	if f.refuse {
		return []project.Finding{{Code: "XPM-S03", Severity: "error", Message: "нет узла", File: "map.yaml"}},
			fmt.Errorf("%w: clinic", project.ErrLayerCheckFailed)
	}
	return []project.Finding{}, nil
}

func (f *memoryFork) Build(_ context.Context, _, slug string, _ []byte) ([]byte, error) {
	return []byte("# " + slug + "\n"), nil
}

func (f *memoryFork) Sweep(context.Context, string, []string, time.Time) error { return nil }

// MergeFindings — помощника слияния у форка в памяти нет.
func (f *memoryFork) MergeFindings(context.Context, string, string, []byte, []byte, []byte) (*project.MergedFindings, error) {
	return nil, fmt.Errorf("%w: no merge helper in memory", project.ErrStrategyUnavailable)
}

func (f *memoryFork) WriteAccess(context.Context, string, string) project.FilesWrite {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.shut {
		return project.FilesWriteClosed
	}
	return project.FilesWriteOpen
}

func (f *memoryFork) Write(_ context.Context, _ string, files []project.MapFile, _ []project.Fingerprint) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.shut {
		return fmt.Errorf("write map files: %w", fs.ErrPermission)
	}
	for _, file := range files {
		if file.Absent {
			delete(f.files, file.Name)
			continue
		}
		f.files[file.Name] = file.Data
	}
	return f.broken
}

const changes = `context: 1
map: xpm:map:clinic
changes:
  - n: 1
    at: "2026-11-29T14:05:00+03:00"
    by: агент
    action: rename
    items:
      - {ref: "xpm:point:clinic/1", field: name, op: изменение, before: a, after: b}
    state: допущение
`

// Сбой посреди папки не оставляет записей; загрузка — журнал, карта и папка с отметкой; повтор ничего не меняет.
func TestLoadProject_Database(t *testing.T) {
	t.Parallel()
	pg := testkit.StartPostgres(t, testkit.WithMigrations(sessionpg.Migrations), testkit.WithMigrationsDir(repopath.Migrations()))
	ctx := identitytest.Admin("a1")
	tx := pg.Transactor(t)
	projects, folders := projectpg.NewRepository(pg.DB(t)), projectpg.NewMapFolderRepository(pg.DB(t))
	maps, journals := xpmpg.NewRepository(pg.DB(t)), journalpg.NewRepository(pg.DB(t))
	clinic, err := os.ReadFile(filepath.Join(filepath.Dir(repopath.Migrations()), "test", "fixtures", "strategy", "docs", "xpm", "zapis-k-vrachu", "map.yaml"))
	require.NoError(t, err)
	fork := &memoryFork{files: map[string][]byte{
		"docs/xpm/clinic/map.yaml":         append(append([]byte{}, clinic...), "colors: []\n"...),
		"docs/xpm/clinic/map.changes.yaml": []byte(changes),
	}}
	acme, err := project.NewProject("acme", "Акме", "/projects/acme")
	require.NoError(t, err)
	require.NoError(t, projects.Insert(context.Background(), acme))
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	trusted := project.NewTrusted(project.TrustedDeps{Projects: projects, Folders: folders, Fork: fork, Tx: tx})
	uc := exchange.NewUsecase(exchange.UsecaseDeps{
		Strategy: newProjectAdapter(trusted), Folders: newProjectAdapter(trusted),
		Maps:     newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Maps: maps, Codec: mapfile.New()})),
		Journals: newJournalsAdapter(journal.NewTrusted(journal.TrustedDeps{Journals: journals, Codec: changesfile.New(), Tx: tx})),
		Comments: newCommentsAdapter(comment.NewTrusted(comment.TrustedDeps{
			Threads: commentpg.NewRepository(pg.DB(t)), Codec: commentsfile.New(), Tx: tx,
		})),
		Findings: findingsOf(pg.DB(t), tx),
		Tx:       tx, Clock: clockkit.NewFixed(at), Policy: exchange.NewPolicy(), Log: logkit.Nop(),
	})

	_, err = uc.LoadProject(ctx, acme.ID)
	require.ErrorIs(t, err, exchange.ErrInvalidMapFiles, "the map is not by the schema: refused before the transaction")
	_, err = journals.Get(context.Background(), acme.ID, "clinic")
	require.ErrorIs(t, err, journal.ErrNotFound, "the folder transaction leaves no journal")
	none, err := folders.List(context.Background(), acme.ID)
	require.NoError(t, err)
	require.Empty(t, none, "the folder transaction leaves no folder")

	fork.files["docs/xpm/clinic/map.yaml"] = clinic
	report, err := uc.LoadProject(ctx, acme.ID)
	require.NoError(t, err)
	require.Equal(t, []exchange.MapLoad{{Slug: "clinic", Outcome: exchange.OutcomeLoaded, Findings: []exchange.Finding{}}}, report.Maps)
	loaded, err := folders.List(context.Background(), acme.ID)
	require.NoError(t, err)
	require.Len(t, loaded, 1)
	require.Equal(t, "агент", loaded[0].Loaded.By)
	require.True(t, at.Equal(loaded[0].Loaded.At))
	m, err := maps.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, clinic, m.Source)
	j, err := journals.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, 1, j.Version())
	require.Equal(t, "2026-11-29T14:05:00+03:00", j.Changes[0].At)

	again, err := uc.LoadProject(ctx, acme.ID)
	require.NoError(t, err)
	require.Equal(t, []exchange.MapLoad{{Slug: "clinic", Outcome: exchange.OutcomeInBase, Findings: []exchange.Finding{}}}, again.Maps)
	same, err := folders.List(context.Background(), acme.ID)
	require.NoError(t, err)
	require.Equal(t, loaded, same, "a repeat changes neither the folder nor its load stamp")
	sameMap, err := maps.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, m, sameMap)
	sameJournal, err := journals.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, j, sameJournal)
}
