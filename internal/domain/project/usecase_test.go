package project_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/project/mocks"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/logkit"
)

var createdAt = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

// connect — вход подключения: путь — ссылка, форк за ней — resolved.
var connect = project.ConnectProjectInput{Org: "acme", Name: "Акме", Strategy: "/projects/acme-link"}

const resolved = "/projects/acme/strategy"

// newUC — usecase на строгих моках репозитория, форков, папок и журналов и настоящей policy: вызов, которого тест не
// ждёт, — провал. Сводку карт проектов ids тест ждёт пустой: папок и журналов у них нет.
func newUC(t *testing.T, repo *mocks.MockProjectRepository, fork *mocks.MockStrategyFork, ids []string, builtin ...*mocks.MockBuiltinMaps) *project.Usecase {
	t.Helper()
	b := mocks.NewMockBuiltinMaps(t)
	if len(builtin) > 0 {
		b = builtin[0]
	}
	folders, journals := mocks.NewMockMapFolderRepository(t), mocks.NewMockMapJournals(t)
	for _, id := range ids {
		folders.EXPECT().List(mock.Anything, id).Return([]*project.MapFolder{}, nil).Once()
		journals.EXPECT().Heads(mock.Anything, id, []string{}).Return(map[string]project.JournalHead{}, nil).Once()
	}
	return newCardsUC(repo, fork, b, folders, journals)
}

// one — сводка карт одного проекта id-1.
var one = []string{"id-1"}

// newCardsUC — usecase, чья сводка карт — по моку папок folders и моку журналов journals.
func newCardsUC(repo *mocks.MockProjectRepository, fork *mocks.MockStrategyFork, builtin *mocks.MockBuiltinMaps,
	folders *mocks.MockMapFolderRepository, journals *mocks.MockMapJournals,
) *project.Usecase {
	return project.NewUsecase(project.UsecaseDeps{
		Projects: repo, Folders: folders, Journals: journals, Fork: fork, Builtin: builtin, Policy: project.NewPolicy(),
		Log: logkit.Nop(),
	})
}

// card — карточка проекта p без карт и правок.
func card(p *project.Project) *project.ProjectCard {
	return &project.ProjectCard{Project: p, Description: p.Description}
}

func stored(strategy string) *project.Project {
	return &project.Project{
		ID: "id-1", Org: "acme", Name: "Акме", Strategy: strategy, State: project.StateActive,
		Origin: project.OriginConnected, Version: 1, CreatedAt: createdAt, UpdatedAt: createdAt,
	}
}

// Новый проект сохраняется с путём без ссылок, который дал форк.
func TestConnectProject_New(t *testing.T) {
	t.Parallel()
	repo, fork := mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t)
	fork.EXPECT().Inspect(mock.Anything, connect.Strategy).Return(resolved, nil).Once()
	repo.EXPECT().GetByOrg(mock.Anything, "acme").Return(nil, project.ErrNotFound).Once()
	repo.EXPECT().Insert(mock.Anything, &project.Project{
		Org: "acme", Name: "Акме", Strategy: resolved, State: project.StateActive, Origin: project.OriginConnected,
	}).RunAndReturn(func(_ context.Context, p *project.Project) error {
		p.ID, p.Version, p.CreatedAt, p.UpdatedAt = "id-1", 1, createdAt, createdAt
		return nil
	}).Once()

	got, err := newUC(t, repo, fork, one).ConnectProject(identitytest.Admin("a1"), connect)

	require.NoError(t, err)
	require.Equal(t, card(stored(resolved)), got)
}

// Описание подключения сохраняется с новым проектом без пробелов по краям.
func TestConnectProject_NewDescribed(t *testing.T) {
	t.Parallel()
	repo, fork := mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t)
	fork.EXPECT().Inspect(mock.Anything, connect.Strategy).Return(resolved, nil).Once()
	repo.EXPECT().GetByOrg(mock.Anything, "acme").Return(nil, project.ErrNotFound).Once()
	repo.EXPECT().Insert(mock.Anything, &project.Project{
		Org: "acme", Name: "Акме", Strategy: resolved, Description: "Запись пациентов", State: project.StateActive,
		Origin: project.OriginConnected,
	}).Return(nil).Once()
	in := connect
	in.Description = "  Запись пациентов\n"

	got, err := newUC(t, repo, fork, []string{""}).ConnectProject(identitytest.Admin("a1"), in)

	require.NoError(t, err)
	require.Equal(t, "Запись пациентов", got.Description)
}

// Тот же форк — проект как есть, без записи: повтор подключения ничего не меняет.
func TestConnectProject_SamePath(t *testing.T) {
	t.Parallel()
	repo, fork := mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t)
	fork.EXPECT().Inspect(mock.Anything, connect.Strategy).Return(resolved, nil).Once()
	repo.EXPECT().GetByOrg(mock.Anything, "acme").Return(stored(resolved), nil).Once()

	got, err := newUC(t, repo, fork, one).ConnectProject(identitytest.Admin("a1"), connect)

	require.NoError(t, err)
	require.Equal(t, card(stored(resolved)), got)
}

// Описание у того же форка: новое пишется, то же и пустое — без записи, прежнее остаётся; перенос без описания
// прежнее описание не стирает.
func TestConnectProject_Redescribed(t *testing.T) {
	t.Parallel()
	described := func(path, text string) *project.Project {
		p := stored(path)
		p.Description = text
		return p
	}
	tests := []struct {
		name, path, was, given string
		write                  bool
		want                   string
	}{
		{"new description", resolved, "Старое", "Новое", true, "Новое"},
		{"same description", resolved, "Старое", "Старое", false, "Старое"},
		{"no description", resolved, "Старое", "", false, "Старое"},
		{"moved without description", "/projects/old", "Старое", "", true, "Старое"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo, fork := mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t)
			fork.EXPECT().Inspect(mock.Anything, connect.Strategy).Return(resolved, nil).Once()
			repo.EXPECT().GetByOrg(mock.Anything, "acme").Return(described(tc.path, tc.was), nil).Once()
			if tc.write {
				repo.EXPECT().Update(mock.Anything, described(resolved, tc.want)).Return(nil).Once()
			}
			in := connect
			in.Description = tc.given

			got, err := newUC(t, repo, fork, one).ConnectProject(identitytest.Admin("a1"), in)

			require.NoError(t, err)
			require.Equal(t, tc.want, got.Project.Description)
			require.Equal(t, tc.want, got.Description)
		})
	}
}

// Проект той же организации по другому пути переносится на него — версия прежняя до записи, новая после.
func TestConnectProject_Moved(t *testing.T) {
	t.Parallel()
	repo, fork := mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t)
	fork.EXPECT().Inspect(mock.Anything, connect.Strategy).Return(resolved, nil).Once()
	repo.EXPECT().GetByOrg(mock.Anything, "acme").Return(stored("/projects/old"), nil).Once()
	repo.EXPECT().Update(mock.Anything, stored(resolved)).RunAndReturn(func(_ context.Context, p *project.Project) error {
		p.Version = 2
		return nil
	}).Once()

	got, err := newUC(t, repo, fork, one).ConnectProject(identitytest.Admin("a1"), connect)

	require.NoError(t, err)
	want := stored(resolved)
	want.Version = 2
	require.Equal(t, card(want), got)
}

// Отказ форка и сбой репозитория доходят до вызывающего как есть; после отказа ничего не пишется.
func TestConnectProject_Errors(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	tests := []struct {
		name  string
		setup func(repo *mocks.MockProjectRepository, fork *mocks.MockStrategyFork)
		want  error
	}{
		{"fork refused", func(_ *mocks.MockProjectRepository, fork *mocks.MockStrategyFork) {
			fork.EXPECT().Inspect(mock.Anything, connect.Strategy).Return("", project.ErrFormatVersionMismatch).Once()
		}, project.ErrFormatVersionMismatch},
		{"lookup failed", func(repo *mocks.MockProjectRepository, fork *mocks.MockStrategyFork) {
			fork.EXPECT().Inspect(mock.Anything, connect.Strategy).Return(resolved, nil).Once()
			repo.EXPECT().GetByOrg(mock.Anything, "acme").Return(nil, failure).Once()
		}, failure},
		{"insert failed", func(repo *mocks.MockProjectRepository, fork *mocks.MockStrategyFork) {
			fork.EXPECT().Inspect(mock.Anything, connect.Strategy).Return(resolved, nil).Once()
			repo.EXPECT().GetByOrg(mock.Anything, "acme").Return(nil, project.ErrNotFound).Once()
			repo.EXPECT().Insert(mock.Anything, mock.Anything).Return(project.ErrStrategyTaken).Once()
		}, project.ErrStrategyTaken},
		{"update failed", func(repo *mocks.MockProjectRepository, fork *mocks.MockStrategyFork) {
			fork.EXPECT().Inspect(mock.Anything, connect.Strategy).Return(resolved, nil).Once()
			repo.EXPECT().GetByOrg(mock.Anything, "acme").Return(stored("/projects/old"), nil).Once()
			repo.EXPECT().Update(mock.Anything, mock.Anything).Return(project.ErrConcurrentUpdate).Once()
		}, project.ErrConcurrentUpdate},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo, fork := mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t)
			tc.setup(repo, fork)

			got, err := newUC(t, repo, fork, nil).ConnectProject(identitytest.Admin("a1"), connect)

			require.ErrorIs(t, err, tc.want)
			require.Nil(t, got)
		})
	}
}

// Негодный вход и отказ policy до форка и репозитория не доходят: строгие моки без ожиданий.
func TestConnectProject_Refused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		ctx  context.Context
		in   project.ConnectProjectInput
		want error
	}{
		{"invalid org", identitytest.Admin("a1"), project.ConnectProjectInput{Org: "Acme", Name: "Акме", Strategy: resolved}, project.ErrInvalidOrg},
		{"invalid path", identitytest.Admin("a1"), project.ConnectProjectInput{Org: "acme", Name: "Акме", Strategy: "acme"}, project.ErrInvalidStrategy},
		{"invalid description", identitytest.Admin("a1"), project.ConnectProjectInput{Org: "acme", Name: "Акме", Strategy: resolved, Description: "a\x00"}, project.ErrInvalidDescription},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := newUC(t, mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t), nil).ConnectProject(tc.ctx, tc.in)

			require.ErrorIs(t, err, tc.want)
		})
	}
	for _, ctx := range []context.Context{identitytest.Client("u1"), identitytest.Anon()} {
		_, err := newUC(t, mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t), nil).ConnectProject(ctx, connect)

		var forbidden *policy.ForbiddenError
		require.ErrorAs(t, err, &forbidden)
	}
}

// Страница списка — нормализованная, встроенные проекты — по порядку описи; отбор по состоянию доходит до хранилища,
// всего — проекты под отбором по счётчикам, счётчики в работе и в архиве — всех проектов.
func TestListProjects(t *testing.T) {
	t.Parallel()
	counts := project.StateCounts{Active: 2, Archived: 1}
	for _, tc := range []struct {
		name  string
		state project.State
		total int
	}{
		{"all", "", 3},
		{"active", project.StateActive, 2},
		{"archived", project.StateArchived, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo, builtin := mocks.NewMockProjectRepository(t), mocks.NewMockBuiltinMaps(t)
			builtin.EXPECT().Catalog().Return(guide).Once()
			repo.EXPECT().Counts(mock.Anything).Return(counts, nil).Once()
			repo.EXPECT().List(mock.Anything, paging.Page{Number: 1, Size: paging.DefaultSize}, []string{"stit-core", "clinic"}, tc.state).
				Return([]*project.Project{stored(resolved)}, nil).Once()

			list, err := newUC(t, repo, mocks.NewMockStrategyFork(t), one, builtin).
				ListProjects(identitytest.Admin("a1"), "", tc.state, paging.Page{})

			require.NoError(t, err)
			require.Equal(t, &project.ProjectList{
				Cards: []project.ProjectCard{*card(stored(resolved))}, Total: tc.total, Counts: counts,
			}, list)
		})
	}
}

// Сводка карт проекта: описание — его; карт в работе — его папки; неразобранные правки — сумма по журналам; последняя
// правка — самая поздняя по времени, а не по строке, при равном времени — первой карты.
func TestListProjects_Cards(t *testing.T) {
	t.Parallel()
	builtinProject := &project.Project{
		ID: "b1", Org: "stit-core", Name: "stit-core", Description: "Путь проекта", Origin: project.OriginBuiltin,
	}
	own := stored(resolved)
	own.Description = "Запись пациентов"
	repo, builtin := mocks.NewMockProjectRepository(t), mocks.NewMockBuiltinMaps(t)
	folders, journals := mocks.NewMockMapFolderRepository(t), mocks.NewMockMapJournals(t)
	builtin.EXPECT().Catalog().Return(catalogOf(0)).Once()
	repo.EXPECT().Counts(mock.Anything).Return(project.StateCounts{Active: 2}, nil).Once()
	repo.EXPECT().List(mock.Anything, mock.Anything, []string{"stit-core"}, project.State("")).
		Return([]*project.Project{builtinProject, own}, nil).Once()
	folder := func(slug string) *project.MapFolder { return &project.MapFolder{Slug: slug} }
	folders.EXPECT().List(mock.Anything, "b1").Return([]*project.MapFolder{folder("kak-rabotat")}, nil).Once()
	journals.EXPECT().Heads(mock.Anything, "b1", []string{"kak-rabotat"}).Return(map[string]project.JournalHead{
		"kak-rabotat": {At: "2026-12-02T10:00:00+03:00", Pending: 1},
	}, nil).Once()
	folders.EXPECT().List(mock.Anything, "id-1").
		Return([]*project.MapFolder{folder("a"), folder("b"), folder("c"), folder("d")}, nil).Once()
	journals.EXPECT().Heads(mock.Anything, "id-1", []string{"a", "b", "c", "d"}).Return(map[string]project.JournalHead{
		"a": {At: "2026-12-02T10:00:00+03:00", Pending: 2},
		"b": {At: "2026-12-02T08:30:00Z", Pending: 3},
		"c": {At: "2026-12-02T11:30:00+03:00"},
	}, nil).Once()

	list, err := newCardsUC(repo, mocks.NewMockStrategyFork(t), builtin, folders, journals).
		ListProjects(identitytest.Admin("a1"), "", "", paging.Page{})

	require.NoError(t, err)
	require.Equal(t, 2, list.Total)
	require.Equal(t, []project.ProjectCard{
		{Project: builtinProject, Description: "Путь проекта", Maps: 1, Pending: 1, LastChangeAt: "2026-12-02T10:00:00+03:00"},
		{Project: own, Description: "Запись пациентов", Maps: 4, Pending: 5, LastChangeAt: "2026-12-02T08:30:00Z"},
	}, list.Cards)
}

// Проект организации — тот, что под её ключом, на первой странице; нет такого или он в другом состоянии, чем отбор, —
// пусто; дальше первой страницы — пусто. Счётчики — всех проектов.
func TestListProjects_Org(t *testing.T) {
	t.Parallel()
	counts := project.StateCounts{Active: 1, Archived: 2}
	tests := []struct {
		name  string
		state project.State
		page  paging.Page
		found *project.Project
		err   error
		want  []project.ProjectCard
		total int
	}{
		{"found", "", paging.Page{}, stored(resolved), nil, []project.ProjectCard{*card(stored(resolved))}, 1},
		{"found in its state", project.StateActive, paging.Page{}, stored(resolved), nil, []project.ProjectCard{*card(stored(resolved))}, 1},
		{"in the other state", project.StateArchived, paging.Page{}, stored(resolved), nil, []project.ProjectCard{}, 0},
		{"past the first page", "", paging.Page{Number: 2, Size: 1}, stored(resolved), nil, []project.ProjectCard{}, 1},
		{"no project", "", paging.Page{}, nil, project.ErrNotFound, []project.ProjectCard{}, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := mocks.NewMockProjectRepository(t)
			repo.EXPECT().Counts(mock.Anything).Return(counts, nil).Once()
			repo.EXPECT().GetByOrg(mock.Anything, "acme").Return(tc.found, tc.err).Once()
			var ids []string
			if len(tc.want) > 0 {
				ids = one
			}

			list, err := newUC(t, repo, mocks.NewMockStrategyFork(t), ids).ListProjects(identitytest.Admin("a1"), "acme", tc.state, tc.page)

			require.NoError(t, err)
			require.Equal(t, &project.ProjectList{Cards: tc.want, Total: tc.total, Counts: counts}, list)
		})
	}
}

func TestListProjects_Errors(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	repo := mocks.NewMockProjectRepository(t)
	repo.EXPECT().Counts(mock.Anything).Return(project.StateCounts{}, failure).Once()
	_, err := newUC(t, repo, mocks.NewMockStrategyFork(t), nil).ListProjects(identitytest.Admin("a1"), "", "", paging.Page{})
	require.ErrorIs(t, err, failure)

	repo, builtin := mocks.NewMockProjectRepository(t), mocks.NewMockBuiltinMaps(t)
	builtin.EXPECT().Catalog().Return(project.BuiltinCatalog{}).Once()
	repo.EXPECT().Counts(mock.Anything).Return(project.StateCounts{Active: 1}, nil).Once()
	repo.EXPECT().List(mock.Anything, mock.Anything, []string{}, project.State("")).Return(nil, failure).Once()
	_, err = newUC(t, repo, mocks.NewMockStrategyFork(t), nil, builtin).ListProjects(identitytest.Admin("a1"), "", "", paging.Page{})
	require.ErrorIs(t, err, failure)

	repo = mocks.NewMockProjectRepository(t)
	repo.EXPECT().Counts(mock.Anything).Return(project.StateCounts{Active: 1}, nil).Once()
	repo.EXPECT().GetByOrg(mock.Anything, "acme").Return(nil, failure).Once()
	_, err = newUC(t, repo, mocks.NewMockStrategyFork(t), nil).ListProjects(identitytest.Admin("a1"), "acme", "", paging.Page{})
	require.ErrorIs(t, err, failure)

	// Сводка карт не прочитана — ни папок, ни журналов: отказ, а не карточка без сводки.
	for _, journalsFail := range []bool{false, true} {
		repo, folders, journals := mocks.NewMockProjectRepository(t), mocks.NewMockMapFolderRepository(t), mocks.NewMockMapJournals(t)
		repo.EXPECT().Counts(mock.Anything).Return(project.StateCounts{Active: 1}, nil).Once()
		repo.EXPECT().GetByOrg(mock.Anything, "acme").Return(stored(resolved), nil).Once()
		if journalsFail {
			folders.EXPECT().List(mock.Anything, "id-1").Return([]*project.MapFolder{}, nil).Once()
			journals.EXPECT().Heads(mock.Anything, "id-1", []string{}).Return(nil, failure).Once()
		} else {
			folders.EXPECT().List(mock.Anything, "id-1").Return(nil, failure).Once()
		}
		list, err := newCardsUC(repo, mocks.NewMockStrategyFork(t), mocks.NewMockBuiltinMaps(t), folders, journals).
			ListProjects(identitytest.Admin("a1"), "acme", "", paging.Page{})
		require.ErrorIs(t, err, failure)
		require.Nil(t, list)
	}

	for _, ctx := range []context.Context{identitytest.Client("u1"), identitytest.Anon()} {
		_, err := newUC(t, mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t), nil).ListProjects(ctx, "acme", "", paging.Page{})

		var forbidden *policy.ForbiddenError
		require.ErrorAs(t, err, &forbidden)
	}
}

// Подключение записано, а сводку карт не прочитать — отказ, а не карточка без сводки.
func TestConnectProject_CardsFailed(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	repo, fork, folders := mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t), mocks.NewMockMapFolderRepository(t)
	fork.EXPECT().Inspect(mock.Anything, connect.Strategy).Return(resolved, nil).Once()
	repo.EXPECT().GetByOrg(mock.Anything, "acme").Return(stored(resolved), nil).Once()
	folders.EXPECT().List(mock.Anything, "id-1").Return(nil, failure).Once()

	got, err := newCardsUC(repo, fork, mocks.NewMockBuiltinMaps(t), folders, mocks.NewMockMapJournals(t)).
		ConnectProject(identitytest.Admin("a1"), connect)

	require.ErrorIs(t, err, failure)
	require.Nil(t, got)
}

// Организация встроенного проекта не подключается и не переносится: отказ до записи.
func TestConnectProject_Builtin(t *testing.T) {
	t.Parallel()
	repo, fork := mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t)
	in := project.ConnectProjectInput{Org: "stit-core", Name: "Учебный проект", Strategy: "/projects/stit-core"}
	fork.EXPECT().Inspect(mock.Anything, in.Strategy).Return(in.Strategy, nil).Once()
	builtin := &project.Project{ID: "b1", Org: "stit-core", Strategy: "/data/projects/stit-core", Origin: project.OriginBuiltin}
	repo.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(builtin, nil).Once()

	got, err := newUC(t, repo, fork, nil).ConnectProject(identitytest.Admin("a1"), in)

	require.ErrorIs(t, err, project.ErrBuiltInProject)
	require.Nil(t, got)
}
