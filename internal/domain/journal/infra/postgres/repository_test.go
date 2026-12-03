//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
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

	request, other := "0193a5c2-7d4e-7c1a-9f00-000000000001", "0193a5c2-7d4e-7c1a-9f00-000000000002"
	rename := []journal.Item{{
		Ref: "xpm:point:clinic/1", Field: "name", Op: journal.OpChange, Before: json.RawMessage(`"Записаться"`),
		After: json.RawMessage(`"Записаться к врачу"`),
	}}
	clinic := &journal.Journal{ProjectID: projectID, Slug: "clinic", Source: []byte("context: 1\n"), Changes: []journal.Change{
		{N: 1, At: "2026-11-29T14:05:00+03:00", By: "аналитик студии", Action: "rename", Refs: []string{"xpm:point:clinic/1"}, Items: rename},
		{
			N: 2, At: "2026-11-29T14:06:30.250+03:00", By: "агент", Action: "add-node", Refs: []string{"xpm:point:clinic/2", "xpm:point:clinic/1"},
			Items: []journal.Item{
				{Ref: "xpm:point:clinic/2", Op: journal.OpAdd, After: json.RawMessage(`{"id": "2", "name": "Прийти"}`)},
				{Ref: "xpm:point:clinic/1", Op: journal.OpMove, Before: json.RawMessage(`null`), After: json.RawMessage(`"2"`)},
			},
			State: journal.StateConfirmed, Decided: &journal.Decision{N: 3, By: "аналитик студии", At: "2026-11-29T15:00:00Z"},
		},
		{N: 3, At: "2026-11-29T15:00:00Z", By: "аналитик студии", Action: "confirm", Refs: []string{"xpm:point:clinic/2"}, Items: []journal.Item{}},
		{N: 4, At: "2026-11-29T15:10:00+03:00", By: "агент", Action: "rename", Refs: []string{"xpm:point:clinic/1"}, Items: rename, State: journal.StateAssumed},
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

	t.Run("append writes the changes, the file and the request key under the row lock", func(t *testing.T) {
		var j *journal.Journal
		next := journal.Change{N: 5, At: "2026-12-02T12:00:00Z", By: "Аналитик", Action: "edit", Refs: []string{"xpm:point:clinic/1"}, Items: rename}
		require.NoError(t, tx.WithTx(ctx, func(txCtx context.Context) error {
			var err error
			if j, err = repo.GetForUpdate(txCtx, projectID, "clinic"); err != nil {
				return err
			}
			writer, err := pg.Pool(t).Begin(ctx)
			require.NoError(t, err)
			defer func() { require.NoError(t, writer.Rollback(ctx)) }()
			_, err = writer.Exec(ctx, `SET LOCAL lock_timeout = '100ms'`)
			require.NoError(t, err)
			_, err = writer.Exec(ctx, `UPDATE journals SET source = source WHERE id = $1`, j.ID)
			var pgErr *pgconn.PgError
			require.ErrorAs(t, err, &pgErr)
			require.Equal(t, "55P03", pgErr.Code, "a write into the locked journal waits for the locking transaction")
			j.Source = []byte("context: 1\nchanges: []\n")
			j.Changes = append(j.Changes, next)
			return repo.Append(txCtx, j, []journal.Change{next}, request, "h1")
		}))
		got, err := repo.Get(ctx, projectID, "clinic")
		require.NoError(t, err)
		require.Equal(t, j, got)
		n, hash, err := repo.Request(ctx, j.ID, request)
		require.NoError(t, err)
		require.Equal(t, []any{5, "h1"}, []any{n, hash}, "the key keeps its change and the body hash")
		for _, key := range [][2]string{{j.ID, other}, {j.ID, "not-a-uuid"}, {"not-a-uuid", request}} {
			_, _, err = repo.Request(ctx, key[0], key[1])
			require.ErrorIs(t, err, journal.ErrNotFound, "journal %s, request %s", key[0], key[1])
		}
		atlas, err := repo.Get(ctx, projectID, "atlas")
		require.NoError(t, err)
		_, _, err = repo.Request(ctx, atlas.ID, request)
		require.ErrorIs(t, err, journal.ErrNotFound, "the key belongs to its journal")
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		_, _, err = repo.Request(canceled, j.ID, request)
		require.ErrorIs(t, err, context.Canceled)
		require.NotErrorIs(t, err, journal.ErrNotFound)
		slug, n, hash, err := repo.ProjectRequest(ctx, projectID, request)
		require.NoError(t, err)
		require.Equal(t, []any{"clinic", 5, "h1"}, []any{slug, n, hash}, "the key of the project leads to its map")
		for _, key := range [][2]string{{projectID, other}, {projectID, "not-a-uuid"}, {"not-a-uuid", request}} {
			_, _, _, err = repo.ProjectRequest(ctx, key[0], key[1])
			require.ErrorIs(t, err, journal.ErrNotFound, "project %s, request %s", key[0], key[1])
		}
		_, _, _, err = repo.ProjectRequest(canceled, projectID, request)
		require.ErrorIs(t, err, context.Canceled)
		require.NotErrorIs(t, err, journal.ErrNotFound)
		appendTx := func(j *journal.Journal, changes []journal.Change, key string) error {
			return tx.WithTx(ctx, func(txCtx context.Context) error { return repo.Append(txCtx, j, changes, key, "") })
		}
		require.NoError(t, appendTx(j, []journal.Change{}, ""), "no changes and no key — only the file")
		require.ErrorContains(t, appendTx(j, []journal.Change{next}, other), "duplicate", "the change number is taken")
		require.Error(t, appendTx(&journal.Journal{ID: "not-a-uuid"}, nil, ""))
		bad := next
		bad.N, bad.Items = 6, []journal.Item{{Ref: "xpm:point:clinic/1", Op: journal.OpAdd, After: json.RawMessage(`{`)}}
		require.Error(t, appendTx(j, []journal.Change{bad}, ""), "items not JSON")
		bad.Items = rename
		require.ErrorContains(t, appendTx(j, []journal.Change{bad}, "not-a-uuid"), "request id")
		require.ErrorContains(t, appendTx(j, []journal.Change{bad}, request), "journal_requests_key", "one change per request key")
		after, err := repo.Get(ctx, projectID, "clinic")
		require.NoError(t, err)
		require.Equal(t, got.Changes, after.Changes, "a failed append leaves the journal as it was")
		_, _, err = repo.Request(ctx, j.ID, other)
		require.ErrorIs(t, err, journal.ErrNotFound, "a failed append leaves no request key")
		clinic = got
	})

	t.Run("set decided writes the state and the decision of one change", func(t *testing.T) {
		decided := clinic.Changes[3]
		decided.State, decided.Decided = journal.StateRejected, &journal.Decision{N: 5, By: "Аналитик", At: "2026-12-02T12:00:00Z"}
		require.NoError(t, tx.WithTx(ctx, func(txCtx context.Context) error { return repo.SetDecided(txCtx, clinic.ID, decided) }))
		got, err := repo.Get(ctx, projectID, "clinic")
		require.NoError(t, err)
		require.Equal(t, decided, got.Changes[3])
		require.Equal(t, clinic.Changes[:3], got.Changes[:3], "other changes stay")
		undecided := decided
		undecided.State, undecided.Decided = "", nil
		require.NoError(t, repo.SetDecided(ctx, clinic.ID, undecided))
		got, err = repo.Get(ctx, projectID, "clinic")
		require.NoError(t, err)
		require.Equal(t, undecided, got.Changes[3], "no state and no decision clear them")
		require.ErrorContains(t, repo.SetDecided(ctx, "not-a-uuid", decided), "journal id")
		broken := decided
		broken.Decided = nil
		require.ErrorContains(t, repo.SetDecided(ctx, clinic.ID, broken), "journal_changes_decided", "a decided state needs its decision")
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		require.ErrorIs(t, repo.SetDecided(canceled, clinic.ID, decided), context.Canceled)
		require.NoError(t, repo.SetDecided(ctx, clinic.ID, clinic.Changes[3]))
	})

	t.Run("items the column cannot give back fail the read", func(t *testing.T) {
		_, err := pg.DB(t).Exec(ctx, `UPDATE journal_changes SET items = '{"ref": 1}' WHERE n = 3`)
		require.NoError(t, err)
		_, err = repo.Get(ctx, projectID, "clinic")
		require.ErrorContains(t, err, "change 3 items")
		_, err = pg.DB(t).Exec(ctx, `UPDATE journal_changes SET items = '[]' WHERE n = 3`)
		require.NoError(t, err)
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
		_, _, err = repo.Request(ctx, again.ID, request)
		require.ErrorIs(t, err, journal.ErrNotFound, "the request keys of the replaced journal go with its changes")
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

	t.Run("delete — the journal of the map of the project goes with its changes and request keys", func(t *testing.T) {
		var otherID string
		require.NoError(t, pg.DB(t).QueryRow(ctx,
			`INSERT INTO projects (org, name, strategy) VALUES ('other', 'Другой', '/projects/other') RETURNING id::text`).Scan(&otherID))
		gone := []*journal.Journal{}
		for _, id := range []string{projectID, otherID} {
			j := &journal.Journal{ProjectID: id, Slug: "gone", Source: []byte("context: 1\n"), Changes: []journal.Change{}}
			require.NoError(t, save(j))
			gone = append(gone, j)
		}
		edit := journal.Change{N: 1, At: "2026-12-03T08:00:00Z", By: "Аналитик", Action: "edit", Refs: []string{"xpm:point:gone/1"}, Items: []journal.Item{{
			Ref: "xpm:point:gone/1", Field: "name", Op: journal.OpChange, Before: json.RawMessage(`"а"`), After: json.RawMessage(`"б"`),
		}}}
		require.NoError(t, tx.WithTx(ctx, func(txCtx context.Context) error {
			gone[0].Changes = []journal.Change{edit}
			return repo.Append(txCtx, gone[0], []journal.Change{edit}, request, "h1")
		}))

		require.NoError(t, repo.Delete(ctx, projectID, "gone"))

		_, err := repo.Get(ctx, projectID, "gone")
		require.ErrorIs(t, err, journal.ErrNotFound)
		_, _, err = repo.Request(ctx, gone[0].ID, request)
		require.ErrorIs(t, err, journal.ErrNotFound, "the request keys go with the journal")
		_, err = repo.Get(ctx, otherID, "gone")
		require.NoError(t, err, "the journal of the map of another project stays")
		_, err = repo.Get(ctx, projectID, "clinic")
		require.NoError(t, err, "another journal of the project stays")
		require.NoError(t, repo.Delete(ctx, projectID, "gone"), "no journal — nothing")
		require.ErrorIs(t, repo.Delete(ctx, "not-a-uuid", "gone"), journal.ErrNotFound)
	})

	t.Run("database failure is not a domain error", func(t *testing.T) {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		require.ErrorIs(t, repo.Delete(canceled, projectID, "clinic"), context.Canceled)
		require.ErrorIs(t, repo.Save(canceled, clinic), context.Canceled)
		_, err := repo.Get(canceled, projectID, "clinic")
		require.ErrorIs(t, err, context.Canceled)
		require.NotErrorIs(t, err, journal.ErrNotFound)
	})
}
