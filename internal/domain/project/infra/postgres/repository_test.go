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

	t.Run("update strategy and description", func(t *testing.T) {
		beta := newProject(t, "beta", "/projects/beta")
		beta.Description = "Бета-стратегия"
		require.NoError(t, repo.Insert(ctx, beta))
		got, err := repo.GetByID(ctx, beta.ID)
		require.NoError(t, err)
		require.Equal(t, "Бета-стратегия", got.Description, "the description is stored with the project")

		moved := *acme
		moved.Strategy = "/projects/acme-2"
		moved.Description = "Запись пациентов"
		require.NoError(t, repo.Update(ctx, &moved))
		require.Equal(t, 2, moved.Version)
		require.True(t, moved.UpdatedAt.After(acme.UpdatedAt), "the database sets the update time")
		got, err = repo.GetByOrg(ctx, "acme")
		require.NoError(t, err)
		require.Equal(t, &moved, got)

		undescribed := *got
		undescribed.Description = ""
		require.NoError(t, repo.Update(ctx, &undescribed))
		got, err = repo.GetByOrg(ctx, "acme")
		require.NoError(t, err)
		require.Empty(t, got.Description, "an empty description is stored as none")
		moved = *got

		stale := *acme
		stale.Strategy = "/projects/acme-3"
		require.ErrorIs(t, repo.Update(ctx, &stale), project.ErrConcurrentUpdate, "version 1 is stale")

		taken := moved
		taken.Strategy = beta.Strategy
		require.ErrorIs(t, repo.Update(ctx, &taken), project.ErrStrategyTaken)

		require.Error(t, repo.Update(ctx, &project.Project{ID: "not-a-uuid", Version: 1}), "an id not from the client is a failure")
	})

	t.Run("list and count", func(t *testing.T) {
		require.NoError(t, repo.Insert(ctx, newProject(t, "alpha", "/projects/alpha")))
		counts, err := repo.Counts(ctx)
		require.NoError(t, err)
		require.Equal(t, project.StateCounts{Active: 3}, counts)

		list, err := repo.List(ctx, paging.Page{Number: 1, Size: 2}, nil, "")
		require.NoError(t, err)
		require.Equal(t, []string{"acme", "alpha"}, orgs(list))
		require.Equal(t, "/projects/acme-2", list[0].Strategy)
		list, err = repo.List(ctx, paging.Page{Number: 2, Size: 2}, nil, "")
		require.NoError(t, err)
		require.Equal(t, []string{"beta"}, orgs(list))
	})

	t.Run("the state is written and filters the list", func(t *testing.T) {
		beta, err := repo.GetByOrg(ctx, "beta")
		require.NoError(t, err)
		require.NoError(t, beta.Archive())
		require.NoError(t, repo.Update(ctx, beta))
		got, err := repo.GetByOrg(ctx, "beta")
		require.NoError(t, err)
		require.Equal(t, project.StateArchived, got.State)
		counts, err := repo.Counts(ctx)
		require.NoError(t, err)
		require.Equal(t, project.StateCounts{Active: 2, Archived: 1}, counts)

		archived, err := repo.List(ctx, paging.Page{Number: 1, Size: 20}, nil, project.StateArchived)
		require.NoError(t, err)
		require.Equal(t, []string{"beta"}, orgs(archived))
		active, err := repo.List(ctx, paging.Page{Number: 1, Size: 20}, nil, project.StateActive)
		require.NoError(t, err)
		require.Equal(t, []string{"acme", "alpha"}, orgs(active))

		got.Unarchive()
		require.NoError(t, repo.Update(ctx, got))
		counts, err = repo.Counts(ctx)
		require.NoError(t, err)
		require.Equal(t, project.StateCounts{Active: 3}, counts)
	})

	t.Run("built-in projects first, in the order of the manifest", func(t *testing.T) {
		for _, b := range []struct{ org, name string }{{"stit-core", "stit-core"}, {"clinic", "Сеть клиник"}} {
			builtin, err := project.NewBuiltinProject(b.org, b.name, "/data/projects/"+b.org)
			require.NoError(t, err)
			require.NoError(t, repo.Insert(ctx, builtin))
		}
		got, err := repo.GetByOrg(ctx, "stit-core")
		require.NoError(t, err)
		require.Equal(t, project.OriginBuiltin, got.Origin)
		manifest := []string{"stit-core", "clinic"}

		list, err := repo.List(ctx, paging.Page{Number: 1, Size: 3}, manifest, "")
		require.NoError(t, err)
		require.Equal(t, []string{"stit-core", "clinic", "acme"}, orgs(list))
		list, err = repo.List(ctx, paging.Page{Number: 2, Size: 3}, manifest, "")
		require.NoError(t, err)
		require.Equal(t, []string{"alpha", "beta"}, orgs(list))
		list, err = repo.List(ctx, paging.Page{Number: 1, Size: 2}, []string{"clinic", "stit-core"}, "")
		require.NoError(t, err)
		require.Equal(t, []string{"clinic", "stit-core"}, orgs(list), "the order of the manifest, not of the names")
		list, err = repo.List(ctx, paging.Page{Number: 1, Size: 3}, []string{"stit-core"}, "")
		require.NoError(t, err)
		require.Equal(t, []string{"stit-core", "clinic", "acme"}, orgs(list), "a built-in project outside the manifest goes after it")
	})

	// Локаль базы образа (musl) сравнивает строки по кодам символов: Ё раньше А, латиница раньше кириллицы.
	t.Run("customer projects by name in Russian order, equal names by organization", func(t *testing.T) {
		for _, c := range []struct{ org, name string }{
			{"acme-ltd", "Acme Ltd"}, {"el-b", "Ель"}, {"yozh", "Ёж"}, {"el-a", "Ель"}, {"apteka", "Аптека"},
		} {
			p, err := project.NewProject(c.org, c.name, "/projects/"+c.org)
			require.NoError(t, err)
			require.NoError(t, repo.Insert(ctx, p))
		}

		list, err := repo.List(ctx, paging.Page{Number: 1, Size: 20}, []string{"stit-core", "clinic"}, "")

		require.NoError(t, err)
		require.Equal(t, []string{"stit-core", "clinic", "apteka", "yozh", "el-a", "el-b", "acme", "alpha", "beta", "acme-ltd"}, orgs(list))
		list, err = repo.List(ctx, paging.Page{Number: 1, Size: 3}, []string{"stit-core"}, "")
		require.NoError(t, err)
		require.Equal(t, []string{"stit-core", "clinic", "apteka"}, orgs(list), "a built-in project outside the manifest goes before the customers")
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
		require.ErrorIs(t, repo.Update(canceled, acme), context.Canceled)
		_, err = repo.List(canceled, paging.Page{Number: 1, Size: 2}, nil, "")
		require.ErrorIs(t, err, context.Canceled)
		_, err = repo.Counts(canceled)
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
