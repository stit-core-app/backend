//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	projectpg "git.stit.tech/stit-core-app/backend/internal/domain/project/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/testkit/repopath"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
	sessionpg "git.stit.tech/stit-core/golibinfra/authnkit/session/pgstore"
	"git.stit.tech/stit-core/golibinfra/testkit"
)

func newProject(t *testing.T, org, strategy string) *project.Project {
	t.Helper()
	p, err := project.NewProject(org, "Заказчик "+org, strategy)
	require.NoError(t, err)
	return p
}

func TestRepository(t *testing.T) {
	t.Parallel()
	// Миграции приложения ссылаются на таблицу сессий кита (0009_agent_sessions): источник кита — раньше.
	pg := testkit.StartPostgres(t, testkit.WithMigrations(sessionpg.Migrations), testkit.WithMigrationsDir(repopath.Migrations()))
	repo := projectpg.NewRepository(pg.DB(t))
	ctx := context.Background()

	acme := newProject(t, "acme", "/projects/acme")
	require.NoError(t, repo.Insert(ctx, acme))
	require.NotEmpty(t, acme.ID)
	require.Equal(t, 1, acme.Version)
	require.WithinDuration(t, time.Now(), acme.CreatedAt, time.Minute, "the database sets the creation time")
	require.Equal(t, acme.CreatedAt, acme.UpdatedAt)

	t.Run("get by org", func(t *testing.T) {
		got, err := repo.GetByOrg(ctx, "acme")
		require.NoError(t, err)
		require.Equal(t, acme, got)
		_, err = repo.GetByOrg(ctx, "beta")
		require.ErrorIs(t, err, project.ErrNotFound)
	})

	t.Run("get by id", func(t *testing.T) {
		got, err := repo.GetByID(ctx, acme.ID)
		require.NoError(t, err)
		require.Equal(t, acme, got)
		for _, id := range []string{"00000000-0000-0000-0000-000000000000", "not-a-uuid"} {
			_, err := repo.GetByID(ctx, id)
			require.ErrorIs(t, err, project.ErrNotFound, "id %q", id)
		}
	})

	t.Run("unique organization and fork", func(t *testing.T) {
		require.ErrorIs(t, repo.Insert(ctx, newProject(t, "beta", "/projects/acme")), project.ErrStrategyTaken)
		require.ErrorIs(t, repo.Insert(ctx, newProject(t, "acme", "/projects/other")), project.ErrConcurrentUpdate)
	})

	t.Run("update strategy", func(t *testing.T) {
		beta := newProject(t, "beta", "/projects/beta")
		require.NoError(t, repo.Insert(ctx, beta))

		moved := *acme
		moved.Strategy = "/projects/acme-2"
		require.NoError(t, repo.UpdateStrategy(ctx, &moved))
		require.Equal(t, 2, moved.Version)
		require.True(t, moved.UpdatedAt.After(acme.UpdatedAt), "the database sets the update time")
		got, err := repo.GetByOrg(ctx, "acme")
		require.NoError(t, err)
		require.Equal(t, &moved, got)

		stale := *acme
		stale.Strategy = "/projects/acme-3"
		require.ErrorIs(t, repo.UpdateStrategy(ctx, &stale), project.ErrConcurrentUpdate, "version 1 is stale")

		taken := moved
		taken.Strategy = beta.Strategy
		require.ErrorIs(t, repo.UpdateStrategy(ctx, &taken), project.ErrStrategyTaken)

		require.Error(t, repo.UpdateStrategy(ctx, &project.Project{ID: "not-a-uuid", Version: 1}), "an id not from the client is a failure")
	})

	t.Run("list and count by organization", func(t *testing.T) {
		require.NoError(t, repo.Insert(ctx, newProject(t, "alpha", "/projects/alpha")))
		n, err := repo.Count(ctx)
		require.NoError(t, err)
		require.Equal(t, 3, n)

		list, err := repo.List(ctx, paging.Page{Number: 1, Size: 2})
		require.NoError(t, err)
		require.Equal(t, []string{"acme", "alpha"}, orgs(list))
		require.Equal(t, "/projects/acme-2", list[0].Strategy)
		list, err = repo.List(ctx, paging.Page{Number: 2, Size: 2})
		require.NoError(t, err)
		require.Equal(t, []string{"beta"}, orgs(list))
	})

	t.Run("database failure is not a domain error", func(t *testing.T) {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		require.ErrorIs(t, repo.Insert(canceled, newProject(t, "gamma", "/projects/gamma")), context.Canceled)
		_, err := repo.GetByOrg(canceled, "acme")
		require.ErrorIs(t, err, context.Canceled)
		require.NotErrorIs(t, err, project.ErrNotFound)
		_, err = repo.GetByID(canceled, acme.ID)
		require.ErrorIs(t, err, context.Canceled)
		require.NotErrorIs(t, err, project.ErrNotFound)
		require.ErrorIs(t, repo.UpdateStrategy(canceled, acme), context.Canceled)
		_, err = repo.List(canceled, paging.Page{Number: 1, Size: 2})
		require.ErrorIs(t, err, context.Canceled)
		_, err = repo.Count(canceled)
		require.ErrorIs(t, err, context.Canceled)
	})
}

func orgs(list []*project.Project) []string {
	out := make([]string, 0, len(list))
	for _, p := range list {
		out = append(out, p.Org)
	}
	return out
}
