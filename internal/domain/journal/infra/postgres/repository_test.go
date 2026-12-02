//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	journalpg "git.stit.tech/stit-core-app/backend/internal/domain/journal/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/testkit/repopath"
	sessionpg "git.stit.tech/stit-core/golibinfra/authnkit/session/pgstore"
	"git.stit.tech/stit-core/golibinfra/testkit"
)

func TestRepository(t *testing.T) {
	t.Parallel()
	// Миграции приложения ссылаются на таблицу сессий кита (0009_agent_sessions): источник кита — раньше.
	pg := testkit.StartPostgres(t, testkit.WithMigrations(sessionpg.Migrations), testkit.WithMigrationsDir(repopath.Migrations()))
	repo, tx := journalpg.NewRepository(pg.DB(t)), pg.Transactor(t)
	ctx := context.Background()
	var projectID string
	require.NoError(t, pg.DB(t).QueryRow(ctx,
		`INSERT INTO projects (org, name, strategy) VALUES ('acme', 'Акме', '/projects/acme') RETURNING id::text`).Scan(&projectID))
	save := func(j *journal.Journal) error {
		return tx.WithTx(ctx, func(txCtx context.Context) error { return repo.Save(txCtx, j) })
	}

	clinic := &journal.Journal{ProjectID: projectID, Slug: "clinic", Source: []byte("context: 1\n"), Changes: []journal.Change{
		{N: 1, At: "2026-11-29T14:05:00+03:00", By: "аналитик студии", Action: "rename", Refs: []string{"xpm:point:clinic/1"}},
		{
			N: 2, At: "2026-11-29T14:06:30.250+03:00", By: "агент", Action: "add-node", Refs: []string{"xpm:point:clinic/2", "xpm:point:clinic/1"},
			State: journal.StateConfirmed, Decided: &journal.Decision{N: 3, By: "аналитик студии", At: "2026-11-29T15:00:00Z"},
		},
		{N: 3, At: "2026-11-29T15:00:00Z", By: "аналитик студии", Action: "confirm", Refs: []string{"xpm:point:clinic/2"}},
		{N: 4, At: "2026-11-29T15:10:00+03:00", By: "агент", Action: "rename", Refs: []string{"xpm:point:clinic/1"}, State: journal.StateAssumed},
	}}
	require.NoError(t, save(clinic))
	require.NotEmpty(t, clinic.ID)
	require.WithinDuration(t, time.Now(), clinic.CreatedAt, time.Minute, "the database sets the creation time")

	got, err := repo.Get(ctx, projectID, "clinic")
	require.NoError(t, err)
	require.Equal(t, clinic, got)

	t.Run("heads are the last change and the pending count of the journals in the base", func(t *testing.T) {
		empty := &journal.Journal{ProjectID: projectID, Slug: "atlas", Changes: []journal.Change{}}
		require.NoError(t, save(empty))
		pending := []string{journal.StateAssumed, journal.StateCollision}
		heads, err := repo.Heads(ctx, projectID, []string{"atlas", "clinic", "other"}, pending)
		require.NoError(t, err)
		require.Equal(t, map[string]journal.Head{
			"atlas":  {},
			"clinic": {Version: 4, At: "2026-11-29T15:10:00+03:00", By: "агент", Pending: 1},
		}, heads)
		heads, err = repo.Heads(ctx, projectID, []string{"clinic"}, []string{journal.StateConfirmed})
		require.NoError(t, err)
		require.Equal(t, 1, heads["clinic"].Pending, "pending counts the given states only")
		_, err = repo.Heads(ctx, "not-a-uuid", []string{"clinic"}, pending)
		require.ErrorIs(t, err, journal.ErrNotFound)
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		_, err = repo.Heads(canceled, projectID, []string{"clinic"}, pending)
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("save again replaces the journal", func(t *testing.T) {
		again := &journal.Journal{ProjectID: projectID, Slug: "clinic", Changes: []journal.Change{clinic.Changes[0]}}
		require.NoError(t, save(again))
		require.Equal(t, clinic.ID, again.ID, "one journal per map of a project")
		require.True(t, again.UpdatedAt.After(clinic.UpdatedAt), "the database sets the update time")

		stored, err := repo.Get(ctx, projectID, "clinic")
		require.NoError(t, err)
		require.Equal(t, again, stored)
		require.Nil(t, stored.Source, "no changes file")
	})

	t.Run("a change against the table rules fails the save", func(t *testing.T) {
		bad := &journal.Journal{ProjectID: projectID, Slug: "broken", Changes: []journal.Change{
			{N: 1, At: "2026-11-29T14:05:00+03:00", By: "агент", Action: "rename", Refs: []string{"xpm:point:broken/1"}, State: "черновик"},
		}}
		require.Error(t, repo.Save(ctx, bad))
		require.Empty(t, bad.ID, "a failed save sets no ID")
	})

	t.Run("not found", func(t *testing.T) {
		for _, key := range [][2]string{{projectID, "other"}, {"00000000-0000-0000-0000-000000000000", "clinic"}, {"not-a-uuid", "clinic"}} {
			_, err := repo.Get(ctx, key[0], key[1])
			require.ErrorIs(t, err, journal.ErrNotFound, "key %v", key)
		}
		for _, id := range []string{"00000000-0000-0000-0000-000000000000", "not-a-uuid"} {
			orphan := &journal.Journal{ProjectID: id, Slug: "clinic"}
			require.ErrorIs(t, save(orphan), journal.ErrNotFound, "project %q", id)
		}
	})

	t.Run("database failure is not a domain error", func(t *testing.T) {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		require.ErrorIs(t, repo.Save(canceled, clinic), context.Canceled)
		_, err := repo.Get(canceled, projectID, "clinic")
		require.ErrorIs(t, err, context.Canceled)
		require.NotErrorIs(t, err, journal.ErrNotFound)
	})
}
