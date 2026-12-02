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

// newUC — usecase на строгих моках репозитория и форков и настоящей policy: вызов, которого тест не ждёт, — провал.
func newUC(t *testing.T, repo *mocks.MockProjectRepository, fork *mocks.MockStrategyFork, builtin ...*mocks.MockBuiltinMaps) *project.Usecase {
	t.Helper()
	b := mocks.NewMockBuiltinMaps(t)
	if len(builtin) > 0 {
		b = builtin[0]
	}
	return project.NewUsecase(project.UsecaseDeps{Projects: repo, Fork: fork, Builtin: b, Policy: project.NewPolicy(), Log: logkit.Nop()})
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

	got, err := newUC(t, repo, fork).ConnectProject(identitytest.Admin("a1"), connect)

	require.NoError(t, err)
	require.Equal(t, stored(resolved), got)
}

// Тот же форк — проект как есть, без записи: повтор подключения ничего не меняет.
func TestConnectProject_SamePath(t *testing.T) {
	t.Parallel()
	repo, fork := mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t)
	fork.EXPECT().Inspect(mock.Anything, connect.Strategy).Return(resolved, nil).Once()
	repo.EXPECT().GetByOrg(mock.Anything, "acme").Return(stored(resolved), nil).Once()

	got, err := newUC(t, repo, fork).ConnectProject(identitytest.Admin("a1"), connect)

	require.NoError(t, err)
	require.Equal(t, stored(resolved), got)
}

// Проект той же организации по другому пути переносится на него — версия прежняя до записи, новая после.
func TestConnectProject_Moved(t *testing.T) {
	t.Parallel()
	repo, fork := mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t)
	fork.EXPECT().Inspect(mock.Anything, connect.Strategy).Return(resolved, nil).Once()
	repo.EXPECT().GetByOrg(mock.Anything, "acme").Return(stored("/projects/old"), nil).Once()
	repo.EXPECT().UpdateStrategy(mock.Anything, stored(resolved)).RunAndReturn(func(_ context.Context, p *project.Project) error {
		p.Version = 2
		return nil
	}).Once()

	got, err := newUC(t, repo, fork).ConnectProject(identitytest.Admin("a1"), connect)

	require.NoError(t, err)
	want := stored(resolved)
	want.Version = 2
	require.Equal(t, want, got)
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
			repo.EXPECT().UpdateStrategy(mock.Anything, mock.Anything).Return(project.ErrConcurrentUpdate).Once()
		}, project.ErrConcurrentUpdate},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo, fork := mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t)
			tc.setup(repo, fork)

			got, err := newUC(t, repo, fork).ConnectProject(identitytest.Admin("a1"), connect)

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
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := newUC(t, mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t)).ConnectProject(tc.ctx, tc.in)

			require.ErrorIs(t, err, tc.want)
		})
	}
	for _, ctx := range []context.Context{identitytest.Client("u1"), identitytest.Anon()} {
		_, err := newUC(t, mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t)).ConnectProject(ctx, connect)

		var forbidden *policy.ForbiddenError
		require.ErrorAs(t, err, &forbidden)
	}
}

// Страница списка — нормализованная, встроенные проекты — по порядку описи, всего — число проектов.
func TestListProjects(t *testing.T) {
	t.Parallel()
	repo, builtin := mocks.NewMockProjectRepository(t), mocks.NewMockBuiltinMaps(t)
	builtin.EXPECT().Catalog().Return(guide).Once()
	repo.EXPECT().Count(mock.Anything).Return(3, nil).Once()
	repo.EXPECT().List(mock.Anything, paging.Page{Number: 1, Size: paging.DefaultSize}, []string{"stit-core", "clinic"}).
		Return([]*project.Project{stored(resolved)}, nil).Once()

	list, total, err := newUC(t, repo, mocks.NewMockStrategyFork(t), builtin).ListProjects(identitytest.Admin("a1"), "", paging.Page{})

	require.NoError(t, err)
	require.Equal(t, 3, total)
	require.Equal(t, []*project.Project{stored(resolved)}, list)
}

// Проект организации — тот, что под её ключом, на первой странице; нет такого — пусто; дальше первой страницы — пусто.
func TestListProjects_Org(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		page  paging.Page
		found *project.Project
		err   error
		want  []*project.Project
		total int
	}{
		{"found", paging.Page{}, stored(resolved), nil, []*project.Project{stored(resolved)}, 1},
		{"past the first page", paging.Page{Number: 2, Size: 1}, stored(resolved), nil, []*project.Project{}, 1},
		{"no project", paging.Page{}, nil, project.ErrNotFound, []*project.Project{}, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := mocks.NewMockProjectRepository(t)
			repo.EXPECT().GetByOrg(mock.Anything, "acme").Return(tc.found, tc.err).Once()

			list, total, err := newUC(t, repo, mocks.NewMockStrategyFork(t)).ListProjects(identitytest.Admin("a1"), "acme", tc.page)

			require.NoError(t, err)
			require.Equal(t, tc.total, total)
			require.Equal(t, tc.want, list)
		})
	}
}

func TestListProjects_Errors(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	repo := mocks.NewMockProjectRepository(t)
	repo.EXPECT().Count(mock.Anything).Return(0, failure).Once()
	_, _, err := newUC(t, repo, mocks.NewMockStrategyFork(t)).ListProjects(identitytest.Admin("a1"), "", paging.Page{})
	require.ErrorIs(t, err, failure)

	repo, builtin := mocks.NewMockProjectRepository(t), mocks.NewMockBuiltinMaps(t)
	builtin.EXPECT().Catalog().Return(project.BuiltinCatalog{}).Once()
	repo.EXPECT().Count(mock.Anything).Return(1, nil).Once()
	repo.EXPECT().List(mock.Anything, mock.Anything, []string{}).Return(nil, failure).Once()
	_, _, err = newUC(t, repo, mocks.NewMockStrategyFork(t), builtin).ListProjects(identitytest.Admin("a1"), "", paging.Page{})
	require.ErrorIs(t, err, failure)

	repo = mocks.NewMockProjectRepository(t)
	repo.EXPECT().GetByOrg(mock.Anything, "acme").Return(nil, failure).Once()
	_, _, err = newUC(t, repo, mocks.NewMockStrategyFork(t)).ListProjects(identitytest.Admin("a1"), "acme", paging.Page{})
	require.ErrorIs(t, err, failure)

	for _, ctx := range []context.Context{identitytest.Client("u1"), identitytest.Anon()} {
		_, _, err := newUC(t, mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t)).ListProjects(ctx, "acme", paging.Page{})

		var forbidden *policy.ForbiddenError
		require.ErrorAs(t, err, &forbidden)
	}
}

// Организация встроенного проекта не подключается и не переносится: отказ до записи.
func TestConnectProject_Builtin(t *testing.T) {
	t.Parallel()
	repo, fork := mocks.NewMockProjectRepository(t), mocks.NewMockStrategyFork(t)
	in := project.ConnectProjectInput{Org: "stit-core", Name: "Учебный проект", Strategy: "/projects/stit-core"}
	fork.EXPECT().Inspect(mock.Anything, in.Strategy).Return(in.Strategy, nil).Once()
	builtin := &project.Project{ID: "b1", Org: "stit-core", Strategy: "/data/projects/stit-core", Origin: project.OriginBuiltin}
	repo.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(builtin, nil).Once()

	got, err := newUC(t, repo, fork).ConnectProject(identitytest.Admin("a1"), in)

	require.ErrorIs(t, err, project.ErrBuiltInProject)
	require.Nil(t, got)
}
