package module

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	projectmocks "git.stit.tech/stit-core-app/backend/internal/domain/project/mocks"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/pgtest"
)

var guideCatalog = project.BuiltinCatalog{Projects: []project.BuiltinProject{
	{Org: "stit-core", Name: "stit-core", Root: "/data/projects/stit-core", Maps: []project.BuiltinMap{
		{Slug: "kak-rabotat", Access: project.AccessReadOnly, Default: true},
	}},
	{Org: "clinic", Name: "Сеть клиник", Root: "/data/projects/clinic", Maps: []project.BuiltinMap{
		{Slug: "zapis-k-vrachu", Access: project.AccessEditable},
	}},
}}

var (
	builtinProject = &project.Project{ID: "b1", Org: "stit-core", Strategy: "/data/projects/stit-core", Origin: project.OriginBuiltin}
	clinicProject  = &project.Project{ID: "c1", Org: "clinic", Strategy: "/data/projects/clinic", Origin: project.OriginBuiltin}
)

// newBuiltinPorts — адаптер встроенного проекта поверх настоящего project.Trusted на строгих моках; опись c Catalog
// отвечает ровно calls раз.
func newBuiltinPorts(t *testing.T, c project.BuiltinCatalog, calls int) (*builtinAdapter, projectPorts, *projectmocks.MockBuiltinMaps) {
	t.Helper()
	m := projectPorts{projectmocks.NewMockProjectRepository(t), projectmocks.NewMockMapFolderRepository(t), projectmocks.NewMockStrategyFork(t)}
	b := projectmocks.NewMockBuiltinMaps(t)
	if calls > 0 {
		b.EXPECT().Catalog().Return(c).Times(calls)
	}
	trusted := project.NewTrusted(project.TrustedDeps{Projects: m.projects, Folders: m.folders, Fork: m.fork, Builtin: b, Tx: pgtest.Identity{}})
	return newBuiltinAdapter(trusted), m, b
}

// Встроенные проекты — их ID по порядку описи; на этом устройстве их нет — пусто.
func TestBuiltinAdapter_Ensure(t *testing.T) {
	t.Parallel()
	a, m, b := newBuiltinPorts(t, guideCatalog, 1)
	m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(builtinProject, nil).Once()
	m.folders.EXPECT().List(mock.Anything, "b1").Return([]*project.MapFolder{{Slug: "kak-rabotat"}}, nil).Once()
	b.EXPECT().Place(mock.Anything, "stit-core", []string{}).Return(nil).Once()
	m.projects.EXPECT().GetByOrg(mock.Anything, "clinic").Return(clinicProject, nil).Once()
	m.folders.EXPECT().List(mock.Anything, "c1").Return([]*project.MapFolder{{Slug: "zapis-k-vrachu"}}, nil).Once()
	b.EXPECT().Place(mock.Anything, "clinic", []string{}).Return(nil).Once()

	ids, err := a.Ensure(context.Background())

	require.NoError(t, err)
	require.Equal(t, []string{"b1", "c1"}, ids)

	none, _, _ := newBuiltinPorts(t, project.BuiltinCatalog{}, 1)
	ids, err = none.Ensure(context.Background())
	require.NoError(t, err)
	require.Empty(t, ids)
}

// Любая ошибка EnsureBuiltinProjects из TrustedErrors и сбой инфраструктуры — встроенные проекты недоступны: причина —
// текстом, sentinel'ы project до exchange не доходят.
func TestBuiltinAdapter_EnsureErrors(t *testing.T) {
	t.Parallel()
	for _, outcome := range append(slices.Clone(project.TrustedErrors["EnsureBuiltinProjects"]), errors.New("db down")) {
		a, m, b := newBuiltinPorts(t, guideCatalog, 1)
		m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(nil, project.ErrNotFound).Once()
		b.EXPECT().Place(mock.Anything, "stit-core", mock.Anything).Return(outcome).Once()

		_, err := a.Ensure(context.Background())

		require.ErrorIs(t, err, exchange.ErrStrategyUnavailable, "%v", outcome)
		require.NotErrorIs(t, err, outcome, "%v reaches exchange", outcome)
		require.ErrorContains(t, err, "built-in project: "+outcome.Error())
	}
}

// Папка карты встроенного проекта заводится с доступом описи и получает отпечатки и отметку — в транзакции
// вызывающего; ошибки RecordBuiltinMapFolder — sentinel'ами exchange.
func TestBuiltinAdapter_Record(t *testing.T) {
	t.Parallel()
	a, m, _ := newBuiltinPorts(t, guideCatalog, 1)
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	files := []exchange.File{{Name: "docs/xpm/kak-rabotat/map.yaml", Data: []byte("xpm: 4\n")}, {Name: "docs/xpm/kak-rabotat/map.changes.yaml", Absent: true}}
	fresh, err := project.NewMapFolder("b1", "kak-rabotat", project.AccessReadOnly, "карта-пример приложения: её только читают")
	require.NoError(t, err)
	m.projects.EXPECT().GetByID(mock.Anything, "b1").Return(builtinProject, nil).Once()
	m.folders.EXPECT().Insert(mock.MatchedBy(pgkit.InTx), fresh).Return(nil).Once()
	m.folders.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "b1", "kak-rabotat").Return(fresh, nil).Once()
	m.folders.EXPECT().Update(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(f *project.MapFolder) bool {
		return f.Loaded != nil && *f.Loaded == project.LoadStamp{By: "приложение", At: at} && slices.Equal(f.Files, project.Fingerprints([]project.MapFile{
			{Name: "docs/xpm/kak-rabotat/map.yaml", Data: []byte("xpm: 4\n")}, {Name: "docs/xpm/kak-rabotat/map.changes.yaml", Absent: true},
		}))
	})).Return(nil).Once()

	require.NoError(t, a.Record(pgkit.WithTestTx(context.Background()), "b1", "kak-rabotat", files, exchange.Stamp{By: "приложение", At: at}))

	translated := map[error]error{
		project.ErrNotFound:         exchange.ErrNotFound,
		project.ErrInvalidMapFolder: exchange.ErrInvalidMapFiles,
		project.ErrConcurrentUpdate: exchange.ErrFilesChanged,
	}
	for _, outcome := range project.TrustedErrors["RecordBuiltinMapFolder"] {
		a, m, _ := newBuiltinPorts(t, guideCatalog, 0)
		m.projects.EXPECT().GetByID(mock.Anything, "b1").Return(nil, outcome).Once()
		err := a.Record(context.Background(), "b1", "kak-rabotat", nil, exchange.Stamp{})
		require.ErrorIs(t, err, translated[outcome], "%v", outcome)
		require.NotErrorIs(t, err, outcome, "%v reaches exchange", outcome)
	}
}

// Карта по умолчанию — проект и папка в типах exchange; её нет — nil; сбой — как есть.
func TestBuiltinAdapter_Default(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	a, m, _ := newBuiltinPorts(t, guideCatalog, 1)
	m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(builtinProject, nil).Once()
	m.folders.EXPECT().List(mock.Anything, "b1").Return([]*project.MapFolder{{
		Slug: "kak-rabotat", Access: project.AccessReadOnly, ReadOnlyReason: "пример", Sync: project.SyncOK,
		Loaded: &project.LoadStamp{By: "приложение", At: at},
	}}, nil).Once()

	got, err := a.Default(context.Background())

	require.NoError(t, err)
	require.Equal(t, &exchange.DefaultMap{ProjectID: "b1", Folder: exchange.Folder{
		Slug: "kak-rabotat", Access: "read-only", ReadOnlyReason: "пример", Sync: "ok", Loaded: &exchange.Stamp{By: "приложение", At: at},
	}}, got)

	none, _, _ := newBuiltinPorts(t, project.BuiltinCatalog{}, 1)
	got, err = none.Default(context.Background())
	require.NoError(t, err)
	require.Nil(t, got)

	failure := errors.New("db down")
	broken, m, _ := newBuiltinPorts(t, guideCatalog, 1)
	m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(nil, failure).Once()
	_, err = broken.Default(context.Background())
	require.ErrorIs(t, err, failure)
}

// Уход карты встроенного проекта — через project.Trusted: перечень карт, которые пора взять заново, замок папки и уход
// её из базы и с диска.
func TestBuiltinAdapter_Retire(t *testing.T) {
	t.Parallel()
	a, m, b := newBuiltinPorts(t, guideCatalog, 0)
	files := []project.MapFile{}
	for _, name := range project.MapFiles("old-map") {
		files = append(files, project.MapFile{Name: name, Absent: true})
	}
	files[0] = project.MapFile{Name: files[0].Name, Data: []byte("xpm: 4\n")}
	folder := &project.MapFolder{
		ProjectID: "c1", Slug: "old-map", Files: project.Fingerprints(files),
		Loaded: &project.LoadStamp{By: "приложение", At: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)},
	}
	edited := *folder
	edited.Slug, edited.Revision = "edited", 1
	m.projects.EXPECT().GetByID(mock.Anything, "c1").Return(clinicProject, nil).Times(4)
	m.folders.EXPECT().List(mock.Anything, "c1").Return([]*project.MapFolder{}, nil).Once()
	m.folders.EXPECT().GetForUpdate(mock.Anything, "c1", "old-map").Return(folder, nil).Once()
	m.folders.EXPECT().GetForUpdate(mock.Anything, "c1", "edited").Return(&edited, nil).Once()
	m.fork.EXPECT().ReadMap(mock.Anything, "/data/projects/clinic", "edited").Return(files, nil).Once()
	m.fork.EXPECT().ReadMap(mock.Anything, "/data/projects/clinic", "old-map").Return(files, nil).Once()
	b.EXPECT().Image("clinic", "old-map").Return(nil).Once()
	m.fork.EXPECT().ReadFolder(mock.Anything, "/data/projects/clinic", "old-map").Return([]project.FolderFile{{MapFile: files[0]}}, nil).Once()
	m.folders.EXPECT().Delete(mock.Anything, "c1", "old-map").Return(nil).Once()
	m.fork.EXPECT().Write(mock.Anything, "/data/projects/clinic", []project.MapFile{{Name: files[0].Name, Absent: true}},
		project.Fingerprints(files[:1])).Return(nil).Once()

	slugs, err := a.Stale(context.Background(), "c1", "приложение")
	require.NoError(t, err)
	require.Equal(t, []string{}, slugs)
	due, err := a.BeginRetire(context.Background(), "c1", "old-map", "приложение")
	require.NoError(t, err)
	require.True(t, due)
	due, err = a.BeginRetire(context.Background(), "c1", "edited", "приложение")
	require.NoError(t, err)
	require.False(t, due, "the map was edited")
	require.NoError(t, a.Retire(context.Background(), "c1", "old-map"))
}

// Ошибки ухода карты из TrustedErrors — sentinel'ами exchange, sentinel'ы project до exchange не доходят; сбой
// инфраструктуры — как есть.
func TestBuiltinAdapter_RetireErrors(t *testing.T) {
	t.Parallel()
	translated := map[error]error{
		project.ErrNotFound:            exchange.ErrMapNotFound,
		project.ErrStrategyUnavailable: exchange.ErrStrategyUnavailable,
		project.ErrOutsideProjects:     exchange.ErrStrategyUnavailable,
		project.ErrStrategyNotFound:    exchange.ErrStrategyUnavailable,
		project.ErrUnreadableMapFile:   exchange.ErrInvalidMapFiles,
		project.ErrFilesChanged:        exchange.ErrFilesDiverged,
	}
	calls := map[string]func(a *builtinAdapter) error{
		"StaleBuiltinMaps": func(a *builtinAdapter) error {
			_, err := a.Stale(context.Background(), "c1", "приложение")
			return err
		},
		"BeginRetireBuiltinMap": func(a *builtinAdapter) error {
			_, err := a.BeginRetire(context.Background(), "c1", "old-map", "приложение")
			return err
		},
		"RetireBuiltinMap": func(a *builtinAdapter) error { return a.Retire(context.Background(), "c1", "old-map") },
	}
	failure := errors.New("db down")
	for method, call := range calls {
		for _, outcome := range append(slices.Clone(project.TrustedErrors[method]), failure) {
			a, m, _ := newBuiltinPorts(t, guideCatalog, 0)
			m.projects.EXPECT().GetByID(mock.Anything, "c1").Return(nil, outcome).Once()

			err := call(a)

			if errors.Is(outcome, failure) {
				require.ErrorIs(t, err, failure, method)
				continue
			}
			require.ErrorIs(t, err, translated[outcome], "%s: %v", method, outcome)
			require.NotErrorIs(t, err, outcome, "%s: %v reaches exchange", method, outcome)
		}
	}
}
