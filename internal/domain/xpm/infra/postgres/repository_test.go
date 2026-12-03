//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	xpmpg "git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/testkit/repopath"
	sessionpg "git.stit.tech/stit-core/golibinfra/authnkit/session/pgstore"
	"git.stit.tech/stit-core/golibinfra/testkit"
)

func TestRepository(t *testing.T) {
	t.Parallel()
	// Миграции приложения ссылаются на таблицу сессий кита (0009_agent_sessions): источник кита — раньше.
	pg := testkit.StartPostgres(t, testkit.WithMigrations(sessionpg.Migrations), testkit.WithMigrationsDir(repopath.Migrations()))
	repo := xpmpg.NewRepository(pg.DB(t))
	ctx := context.Background()
	var projectID string
	require.NoError(t, pg.DB(t).QueryRow(ctx,
		`INSERT INTO projects (org, name, strategy) VALUES ('acme', 'Акме', '/projects/acme') RETURNING id::text`).Scan(&projectID))

	clinic := &xpm.Map{
		ProjectID: projectID, Slug: "clinic", Name: "Запись к врачу", Status: "draft", Source: []byte("xpm: 4\n"),
		Order: xpm.ListOrder{
			Stages: []string{"appeal"}, Channels: []string{"web", "sms"}, Nodes: []string{"С1", "1"}, Zones: []string{},
			Corridors: []string{"k1"},
		},
	}
	require.NoError(t, repo.Save(ctx, clinic))
	require.NotEmpty(t, clinic.ID)
	require.WithinDuration(t, time.Now(), clinic.CreatedAt, time.Minute, "the database sets the creation time")

	got, err := repo.Get(ctx, projectID, "clinic")
	require.NoError(t, err)
	require.Equal(t, clinic, got)

	t.Run("heads are the name, status and file of the maps in the base", func(t *testing.T) {
		heads, err := repo.Heads(ctx, projectID, []string{"other", "clinic"})
		require.NoError(t, err)
		require.Equal(t, []*xpm.Map{
			{ProjectID: projectID, Slug: "clinic", Name: "Запись к врачу", Status: "draft", Source: []byte("xpm: 4\n")},
		}, heads)
		_, err = repo.Heads(ctx, "not-a-uuid", []string{"clinic"})
		require.ErrorIs(t, err, xpm.ErrNotFound)
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		_, err = repo.Heads(canceled, projectID, []string{"clinic"})
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("save again replaces the map", func(t *testing.T) {
		again := *got
		again.ID, again.Status, again.Source = "", "stable", []byte("xpm: 4\nmap: {}\n")
		again.Order.Nodes = []string{"1", "С1"}
		require.NoError(t, repo.Save(ctx, &again))
		require.Equal(t, clinic.ID, again.ID, "one map per folder of a project")
		require.Equal(t, clinic.CreatedAt, again.CreatedAt)
		require.True(t, again.UpdatedAt.After(clinic.UpdatedAt), "the database sets the update time")

		stored, err := repo.Get(ctx, projectID, "clinic")
		require.NoError(t, err)
		require.Equal(t, &again, stored)
	})

	t.Run("not found", func(t *testing.T) {
		for _, key := range [][2]string{{projectID, "other"}, {"00000000-0000-0000-0000-000000000000", "clinic"}, {"not-a-uuid", "clinic"}} {
			_, err := repo.Get(ctx, key[0], key[1])
			require.ErrorIs(t, err, xpm.ErrNotFound, "key %v", key)
		}
		for _, id := range []string{"00000000-0000-0000-0000-000000000000", "not-a-uuid"} {
			orphan := *clinic
			orphan.ProjectID = id
			require.ErrorIs(t, repo.Save(ctx, &orphan), xpm.ErrNotFound, "project %q", id)
		}
	})

	t.Run("delete — the map of the project goes; no map — nothing", func(t *testing.T) {
		var otherID string
		require.NoError(t, pg.DB(t).QueryRow(ctx,
			`INSERT INTO projects (org, name, strategy) VALUES ('other', 'Другой', '/projects/other') RETURNING id::text`).Scan(&otherID))
		for _, id := range []string{projectID, otherID} {
			gone := *clinic
			gone.ID, gone.ProjectID, gone.Slug = "", id, "gone"
			require.NoError(t, repo.Save(ctx, &gone))
		}
		require.NoError(t, repo.Delete(ctx, projectID, "gone"))
		_, err := repo.Get(ctx, projectID, "gone")
		require.ErrorIs(t, err, xpm.ErrNotFound)
		_, err = repo.Get(ctx, otherID, "gone")
		require.NoError(t, err, "the map of another project stays")
		_, err = repo.Get(ctx, projectID, "clinic")
		require.NoError(t, err, "another map of the project stays")
		require.NoError(t, repo.Delete(ctx, projectID, "gone"), "no map — nothing")
		require.ErrorIs(t, repo.Delete(ctx, "not-a-uuid", "gone"), xpm.ErrNotFound)
	})

	t.Run("database failure is not a domain error", func(t *testing.T) {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		require.ErrorIs(t, repo.Delete(canceled, projectID, "clinic"), context.Canceled)
		require.ErrorIs(t, repo.Save(canceled, clinic), context.Canceled)
		_, err := repo.Get(canceled, projectID, "clinic")
		require.ErrorIs(t, err, context.Canceled)
		require.NotErrorIs(t, err, xpm.ErrNotFound)
	})
}
