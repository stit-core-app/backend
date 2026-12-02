package project_test

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/project/mocks"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/pgtest"
)

type trustedMocks struct {
	projects *mocks.MockProjectRepository
	folders  *mocks.MockMapFolderRepository
	fork     *mocks.MockStrategyFork
}

// newTrusted — Trusted на строгих моках: вызов, которого тест не ждёт, — провал; транзакция — та же ctx.
func newTrusted(t *testing.T) (*project.Trusted, trustedMocks) {
	t.Helper()
	m := trustedMocks{mocks.NewMockProjectRepository(t), mocks.NewMockMapFolderRepository(t), mocks.NewMockStrategyFork(t)}
	return project.NewTrusted(project.TrustedDeps{Projects: m.projects, Folders: m.folders, Fork: m.fork, Tx: pgtest.Identity{}}), m
}

func TestTrusted_ListMaps(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	m.fork.EXPECT().Maps(mock.Anything, resolved).Return([]string{"clinic"}, nil).Once()

	slugs, err := tr.ListMaps(context.Background(), "p1")

	require.NoError(t, err)
	require.Equal(t, []string{"clinic"}, slugs)
}

func TestTrusted_ReadMap(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	files := []project.MapFile{{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}}
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Once()

	got, err := tr.ReadMap(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, files, got)
}

// Проверка карты — утилитой слоя по пути форка проекта: находки как есть.
func TestTrusted_CheckMap(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	findings := []project.Finding{{Code: "XPM-W01", Severity: "warning", Message: "нет этапов", File: "docs/xpm/clinic/map.yaml"}}
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	files := []project.MapFile{{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}}
	m.fork.EXPECT().Check(mock.Anything, resolved, "clinic").Return(findings, files, nil).Once()

	got, read, err := tr.CheckMap(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, findings, got)
	require.Equal(t, files, read)
}

// Папки карт проекта — из базы, когда проект есть.
func TestTrusted_ListMapFolders(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	folders := []*project.MapFolder{loadedFolder(t)}
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	m.folders.EXPECT().List(mock.Anything, "p1").Return(folders, nil).Once()

	got, err := tr.ListMapFolders(context.Background(), "p1")

	require.NoError(t, err)
	require.Equal(t, folders, got)
}

// Новая папка — заводится в транзакции; загрузка — папка под замком получает отпечатки и отметку.
func TestTrusted_RecordMapFolderSync(t *testing.T) {
	t.Parallel()
	t.Run("new folder", func(t *testing.T) {
		t.Parallel()
		tr, m := newTrusted(t)
		want := &project.MapFolder{ProjectID: "p1", Slug: "clinic", Access: project.AccessEditable, Files: []project.Fingerprint{}, Sync: project.SyncOK}
		m.folders.EXPECT().Insert(mock.MatchedBy(pgkit.InTx), want).Return(nil).Once()

		got, err := tr.RecordMapFolderSync(context.Background(), project.RecordMapFolderSyncInput{
			ProjectID: "p1", Slug: "clinic", Outcome: project.OutcomeNew, Access: project.AccessEditable,
		})

		require.NoError(t, err)
		require.Equal(t, want, got)
	})
	t.Run("loaded", func(t *testing.T) {
		t.Parallel()
		tr, m := newTrusted(t)
		files := disk(map[string]string{"map.yaml": "m2"})
		want := loadedFolder(t)
		require.NoError(t, want.RecordLoaded(files, stamp))
		m.folders.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(loadedFolder(t), nil).Once()
		m.folders.EXPECT().Update(mock.MatchedBy(pgkit.InTx), want).Return(nil).Once()

		got, err := tr.RecordMapFolderSync(context.Background(), project.RecordMapFolderSyncInput{
			ProjectID: "p1", Slug: "clinic", Outcome: project.OutcomeLoaded, Files: files, Stamp: stamp,
		})

		require.NoError(t, err)
		require.Equal(t, want, got)
	})
}

// На каждом исходе своих портов метод Trusted отдаёт ровно ошибки своей строки TrustedErrors и сбои
// инфраструктуры; каждая ошибка строки достижима.
func TestTrusted_ErrorsAreDeclared(t *testing.T) {
	t.Parallel()
	infra := errors.New("db down")
	forkErrs := []error{infra, project.ErrStrategyUnavailable, project.ErrOutsideProjects, project.ErrStrategyNotFound, project.ErrUnreadableMapFile}
	loaded := project.RecordMapFolderSyncInput{ProjectID: "p1", Slug: "clinic", Outcome: project.OutcomeLoaded, Files: disk(nil), Stamp: stamp}
	newFolder := project.RecordMapFolderSyncInput{ProjectID: "p1", Slug: "clinic", Outcome: project.OutcomeNew, Access: project.AccessEditable}
	type path struct {
		outcomes []error // исходы порта по его контракту; nil — путь без порта
		call     func(t *testing.T, outcome error) error
	}
	checkErrs := append(slices.Clone(forkErrs), project.ErrFormatVersionMismatch, project.ErrLayerCheckFailed,
		project.ErrLayerUtilityFailed, project.ErrInvalidMapFolder)
	calls := map[string][]path{
		"CheckMap": {
			{nil, func(t *testing.T, _ error) error {
				tr, _ := newTrusted(t)
				_, _, err := tr.CheckMap(context.Background(), "p1", "../etc")
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				_, _, err := tr.CheckMap(context.Background(), "p1", "clinic")
				return err
			}},
			{checkErrs, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().Check(mock.Anything, resolved, "clinic").Return(nil, nil, outcome).Once()
				_, _, err := tr.CheckMap(context.Background(), "p1", "clinic")
				return err
			}},
		},
		"ListMapFolders": {
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.ListMapFolders(context.Background(), "p1")
				return err
			}},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.folders.EXPECT().List(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.ListMapFolders(context.Background(), "p1")
				return err
			}},
		},
		"ListMaps": {
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.ListMaps(context.Background(), "p1")
				return err
			}},
			{forkErrs, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().Maps(mock.Anything, resolved).Return(nil, outcome).Once()
				_, err := tr.ListMaps(context.Background(), "p1")
				return err
			}},
		},
		"ReadMap": {
			{nil, func(t *testing.T, _ error) error {
				tr, _ := newTrusted(t)
				_, err := tr.ReadMap(context.Background(), "p1", "../etc")
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.ReadMap(context.Background(), "p1", "clinic")
				return err
			}},
			{forkErrs, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(nil, outcome).Once()
				_, err := tr.ReadMap(context.Background(), "p1", "clinic")
				return err
			}},
		},
		"RecordMapFolderSync": {
			{nil, func(t *testing.T, _ error) error {
				tr, _ := newTrusted(t)
				unknown := newFolder
				unknown.Outcome = "removed"
				_, err := tr.RecordMapFolderSync(context.Background(), unknown)
				return err
			}},
			{nil, func(t *testing.T, _ error) error {
				tr, _ := newTrusted(t)
				bad := newFolder
				bad.Slug = "Clinic"
				_, err := tr.RecordMapFolderSync(context.Background(), bad)
				return err
			}},
			{[]error{infra, project.ErrNotFound, project.ErrConcurrentUpdate}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.folders.EXPECT().Insert(mock.Anything, mock.Anything).Return(outcome).Once()
				_, err := tr.RecordMapFolderSync(context.Background(), newFolder)
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
				_, err := tr.RecordMapFolderSync(context.Background(), loaded)
				return err
			}},
			{nil, func(t *testing.T, _ error) error {
				tr, m := newTrusted(t)
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(loadedFolder(t), nil).Once()
				bad := loaded
				bad.Stamp.By = ""
				_, err := tr.RecordMapFolderSync(context.Background(), bad)
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(loadedFolder(t), nil).Once()
				m.folders.EXPECT().Update(mock.Anything, mock.Anything).Return(outcome).Once()
				_, err := tr.RecordMapFolderSync(context.Background(), loaded)
				return err
			}},
		},
	}
	var methods []string
	for m := range reflect.TypeFor[*project.Trusted]().Methods() {
		methods = append(methods, m.Name)
	}
	require.Equal(t, methods, slices.Sorted(maps.Keys(project.TrustedErrors)), "every method of Trusted has its line in TrustedErrors")
	require.Equal(t, methods, slices.Sorted(maps.Keys(calls)), "every method of Trusted has its outcomes here")
	for name, paths := range calls {
		var produced []error
		for _, p := range paths {
			for _, outcome := range append([]error{nil}, p.outcomes...)[min(len(p.outcomes), 1):] {
				err := p.call(t, outcome)
				require.Error(t, err, "%s: outcome %v", name, outcome)
				if errors.Is(err, infra) {
					require.Equal(t, infra, outcome, "%s: an infrastructure failure comes from the port", name)
					continue
				}
				i := slices.IndexFunc(project.TrustedErrors[name], func(e error) bool { return errors.Is(err, e) })
				require.NotEqual(t, -1, i, "%v is not in TrustedErrors[%q]", err, name)
				produced = append(produced, project.TrustedErrors[name][i])
			}
		}
		for _, listed := range project.TrustedErrors[name] {
			require.Contains(t, produced, listed, "TrustedErrors[%q] lists %v, which the method never returns", name, listed)
		}
	}
}
