//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/comment"
	commentpg "git.stit.tech/stit-core-app/backend/internal/domain/comment/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/testkit/repopath"
	sessionpg "git.stit.tech/stit-core/golibinfra/authnkit/session/pgstore"
	"git.stit.tech/stit-core/golibinfra/testkit"
)

func TestRepository(t *testing.T) {
	t.Parallel()
	// Миграции приложения ссылаются на таблицу сессий кита (0009_agent_sessions): источник кита — раньше.
	pg := testkit.StartPostgres(t, testkit.WithMigrations(sessionpg.Migrations), testkit.WithMigrationsDir(repopath.Migrations()))
	repo, tx := commentpg.NewRepository(pg.DB(t)), pg.Transactor(t)
	ctx := context.Background()
	var projectID string
	require.NoError(t, pg.DB(t).QueryRow(ctx,
		`INSERT INTO projects (org, name, strategy) VALUES ('acme', 'Акме', '/projects/acme') RETURNING id::text`).Scan(&projectID))
	replace := func(slug string, threads []*comment.Thread) error {
		return tx.WithTx(ctx, func(txCtx context.Context) error { return repo.Replace(txCtx, projectID, slug, threads) })
	}
	at := "2026-11-29T14:05:00+03:00"
	resolved := &comment.Thread{
		ProjectID: projectID, Slug: "clinic", N: 3, Ref: "xpm:point:clinic/1", Field: "name", State: comment.StateResolved,
		Resolved: &comment.Stamp{By: "аналитик студии", At: at}, Version: 1,
		Posts: []comment.Post{{By: "агент", At: at, Text: "Кто звонит?"}, {By: "аналитик студии", At: at, Text: "Колл-центр"}},
	}
	deleted := &comment.Thread{
		ProjectID: projectID, Slug: "clinic", N: 1, Ref: "xpm:map:clinic", State: comment.StateOpen, Version: 2,
		Posts: []comment.Post{{By: "агент", At: at, Text: "Где этапы?"}}, Deleted: &comment.Stamp{By: "агент", At: at},
	}
	require.NoError(t, replace("clinic", []*comment.Thread{resolved, deleted}))
	require.NoError(t, replace("atlas", []*comment.Thread{{
		ProjectID: projectID, Slug: "atlas", N: 1, Ref: "xpm:map:atlas", State: comment.StateOpen, Version: 1,
		Posts: []comment.Post{{By: "агент", At: at, Text: "Чья карта?"}},
	}}))

	got, err := repo.List(ctx, projectID, "clinic")

	require.NoError(t, err)
	require.Len(t, got, 2)
	for _, th := range got {
		require.NotEmpty(t, th.ID)
		require.WithinDuration(t, time.Now(), th.CreatedAt, time.Minute, "the database sets the creation time")
		th.ID, th.CreatedAt, th.UpdatedAt = "", time.Time{}, time.Time{}
	}
	require.Equal(t, []*comment.Thread{deleted, resolved}, got, "threads of the map by number, the deleted one too")

	t.Run("replace drops the threads of the map, the deleted ones too, and keeps other maps", func(t *testing.T) {
		require.NoError(t, replace("clinic", nil))
		got, err := repo.List(ctx, projectID, "clinic")
		require.NoError(t, err)
		require.Empty(t, got)
		other, err := repo.List(ctx, projectID, "atlas")
		require.NoError(t, err)
		require.Len(t, other, 1)
	})

	t.Run("a project that is not there", func(t *testing.T) {
		missing := "0193a5c2-7d4e-7c1a-9f00-000000000009"
		err := tx.WithTx(ctx, func(txCtx context.Context) error {
			return repo.Replace(txCtx, missing, "clinic", []*comment.Thread{resolved})
		})
		require.ErrorIs(t, err, comment.ErrNotFound)
		require.ErrorIs(t, repo.Replace(ctx, "not-a-uuid", "clinic", nil), comment.ErrNotFound)
		got, err := repo.List(ctx, "not-a-uuid", "clinic")
		require.NoError(t, err)
		require.Empty(t, got)
	})

	t.Run("a row against the checks or posts that are not posts are errors, not a missing project", func(t *testing.T) {
		err := tx.WithTx(ctx, func(txCtx context.Context) error {
			return repo.Replace(txCtx, projectID, "zeta", []*comment.Thread{{
				N: 1, Ref: "xpm:map:zeta", State: "закрыт", Version: 1,
				Posts: []comment.Post{{By: "агент", At: at, Text: "?"}},
			}})
		})
		require.Error(t, err)
		require.NotErrorIs(t, err, comment.ErrNotFound)
		_, err = pg.DB(t).Exec(ctx, `INSERT INTO comment_threads (project_id, map_ref, n, ref, state, posts)
			VALUES ($1, 'xpm:map:broken', 1, 'xpm:map:broken', 'открыт', '["x"]')`, projectID)
		require.NoError(t, err)
		_, err = repo.List(ctx, projectID, "broken")
		require.ErrorContains(t, err, "posts")
	})

	t.Run("insert, update and request keys of a thread", func(t *testing.T) {
		key := "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0b"
		th := &comment.Thread{
			ProjectID: projectID, Slug: "kappa", N: 1, Ref: "xpm:map:kappa", State: comment.StateOpen, Version: 1,
			Posts: []comment.Post{{By: "агент", At: at, Text: "?"}},
		}
		request := comment.Request{ProjectID: projectID, Slug: "kappa", RequestID: key, PostN: 1, Hash: "h1"}
		require.NoError(t, tx.WithTx(ctx, func(txCtx context.Context) error {
			if err := repo.Insert(txCtx, th); err != nil {
				return err
			}
			request.ThreadID = th.ID
			return repo.RecordRequest(txCtx, request)
		}))
		require.NotEmpty(t, th.ID)
		require.WithinDuration(t, time.Now(), th.CreatedAt, time.Minute)
		got, err := repo.Request(ctx, projectID, "kappa", key)
		require.NoError(t, err)
		require.Equal(t, &request, got)
		for _, args := range [][]string{{projectID, "other", key}, {"not-a-uuid", "kappa", key}, {projectID, "kappa", "not-a-uuid"}} {
			none, err := repo.Request(ctx, args[0], args[1], args[2])
			require.NoError(t, err)
			require.Nil(t, none)
		}

		th.Posts = append(th.Posts, comment.Post{By: "Аналитик", At: at, Text: "Да"})
		th.State, th.Resolved, th.Deleted = comment.StateResolved, &comment.Stamp{By: "Аналитик", At: at}, &comment.Stamp{By: "агент", At: at}
		require.NoError(t, repo.Update(ctx, th))
		require.Equal(t, 2, th.Version)
		listed, err := repo.List(ctx, projectID, "kappa")
		require.NoError(t, err)
		require.Len(t, listed, 1)
		require.Equal(t, []any{th.Posts, th.State, th.Resolved, th.Deleted, 2}, []any{
			listed[0].Posts, listed[0].State, listed[0].Resolved, listed[0].Deleted, listed[0].Version,
		})
		stale := *th
		stale.Version = 1
		require.ErrorIs(t, repo.Update(ctx, &stale), comment.ErrThreadNotFound, "the version moved on")
		require.ErrorIs(t, repo.Update(ctx, &comment.Thread{ID: "not-a-uuid"}), comment.ErrThreadNotFound)
		require.ErrorIs(t, repo.Insert(ctx, &comment.Thread{ProjectID: "not-a-uuid"}), comment.ErrNotFound)
		gone := *th
		gone.ProjectID = "0193a5c2-7d4e-7c1a-9f00-000000000009"
		require.ErrorIs(t, repo.Insert(ctx, &gone), comment.ErrNotFound, "no such project")
		bad := request
		bad.ThreadID = "not-a-uuid"
		require.ErrorIs(t, repo.RecordRequest(ctx, bad), comment.ErrThreadNotFound)
		bad = request
		bad.ProjectID = "not-a-uuid"
		require.ErrorIs(t, repo.RecordRequest(ctx, bad), comment.ErrNotFound)
		bad = request
		bad.RequestID = "not-a-uuid"
		require.Error(t, repo.RecordRequest(ctx, bad))
		require.Error(t, repo.RecordRequest(ctx, request), "a key is recorded once")

		canceled, cancel := context.WithCancel(ctx)
		cancel()
		err = repo.Update(canceled, th)
		require.ErrorIs(t, err, context.Canceled)
		require.NotErrorIs(t, err, comment.ErrThreadNotFound)
		_, err = repo.Request(canceled, projectID, "kappa", key)
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("a database failure is an error with its cause", func(t *testing.T) {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		err := repo.Replace(canceled, projectID, "clinic", []*comment.Thread{resolved})
		require.ErrorIs(t, err, context.Canceled)
		require.NotErrorIs(t, err, comment.ErrNotFound)
		_, err = repo.List(canceled, projectID, "clinic")
		require.ErrorIs(t, err, context.Canceled)
	})
}
