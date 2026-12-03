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
	sessionpg "git.stit.tech/stit-core/golibinfra/authnkit/session/pgstore"
	"git.stit.tech/stit-core/golibinfra/testkit"
)

func TestMapFolderRepository(t *testing.T) {
	t.Parallel()
	pg := testkit.StartPostgres(t, testkit.WithMigrations(sessionpg.Migrations), testkit.WithMigrationsDir(repopath.Migrations()))
	projects, repo := projectpg.NewRepository(pg.DB(t)), projectpg.NewMapFolderRepository(pg.DB(t))
	tx := pg.Transactor(t)
	ctx := context.Background()
	acme := newProject(t, "acme", "/projects/acme")
	require.NoError(t, projects.Insert(ctx, acme))

	clinic, err := project.NewMapFolder(acme.ID, "clinic", project.AccessEditable, "")
	require.NoError(t, err)
	require.NoError(t, repo.Insert(ctx, clinic))
	require.NotEmpty(t, clinic.ID)
	require.WithinDuration(t, time.Now(), clinic.CreatedAt, time.Minute, "the database sets the creation time")

	t.Run("get for update", func(t *testing.T) {
		require.NoError(t, tx.WithTx(ctx, func(txCtx context.Context) error {
			got, err := repo.GetForUpdate(txCtx, acme.ID, "clinic")
			require.NoError(t, err)
			require.Equal(t, clinic, got)
			return nil
		}))
		for _, key := range [][2]string{{acme.ID, "other"}, {"00000000-0000-0000-0000-000000000000", "clinic"}, {"not-a-uuid", "clinic"}} {
			_, err := repo.GetForUpdate(ctx, key[0], key[1])
			require.ErrorIs(t, err, project.ErrNotFound, "key %v", key)
		}
	})

	t.Run("update keeps fingerprints, counters and the load stamp", func(t *testing.T) {
		loaded := *clinic
		at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
		require.NoError(t, loaded.RecordLoaded([]project.Fingerprint{{Name: "docs/xpm/clinic/map.yaml", SHA256: "aa"}, {Name: "docs/xpm/clinic/map.marks.yaml"}},
			project.LoadStamp{By: "агент", At: at}))
		loaded.Revision, loaded.WrittenRevision, loaded.Sync = 2, 1, project.SyncBehind
		require.NoError(t, repo.Update(ctx, &loaded))
		require.True(t, loaded.UpdatedAt.After(clinic.UpdatedAt), "the database sets the update time")

		got, err := repo.GetForUpdate(ctx, acme.ID, "clinic")
		require.NoError(t, err)
		require.True(t, at.Equal(got.Loaded.At), "the load time is the stamp's, in the database time zone")
		got.Loaded.At = at
		require.Equal(t, &loaded, got)

		require.ErrorIs(t, repo.Update(ctx, &project.MapFolder{ID: "00000000-0000-0000-0000-000000000000", Files: []project.Fingerprint{}}), project.ErrNotFound)
		require.Error(t, repo.Update(ctx, &project.MapFolder{ID: "not-a-uuid"}), "an id not from the client is a failure")
		broken := loaded
		broken.WrittenRevision = 3
		require.Error(t, repo.Update(ctx, &broken), "written revision over the revision")
	})

	t.Run("behind — folders of all projects whose files lag behind; the write time goes and comes back", func(t *testing.T) {
		behind, err := repo.ListBehind(ctx)
		require.NoError(t, err)
		require.Len(t, behind, 1)
		require.Equal(t, []string{acme.ID, "clinic"}, []string{behind[0].ProjectID, behind[0].Slug})
		at := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
		behind[0].RecordWritten(behind[0].Files, nil, at)
		require.NoError(t, repo.Update(ctx, behind[0]))

		got, err := repo.GetForUpdate(ctx, acme.ID, "clinic")
		require.NoError(t, err)
		require.True(t, at.Equal(*got.WrittenAt), "the write time is the folder's, in the database time zone")
		require.Equal(t, project.SyncOK, got.Sync)
		none, err := repo.ListBehind(ctx)
		require.NoError(t, err)
		require.Empty(t, none)
	})

	t.Run("list — folders of the project by map address", func(t *testing.T) {
		atlas, err := project.NewMapFolder(acme.ID, "atlas", project.AccessReadOnly, "чужая карта")
		require.NoError(t, err)
		require.NoError(t, repo.Insert(ctx, atlas))
		other := newProject(t, "other", "/projects/other")
		require.NoError(t, projects.Insert(ctx, other))

		list, err := repo.List(ctx, acme.ID)
		require.NoError(t, err)
		require.Len(t, list, 2)
		require.Equal(t, atlas, list[0])
		require.Equal(t, "clinic", list[1].Slug)
		all, err := repo.ListAll(ctx)
		require.NoError(t, err)
		require.Len(t, all, 2, "folders of all projects")
		require.Equal(t, atlas, all[0])
		require.Equal(t, "clinic", all[1].Slug)
		for _, id := range []string{other.ID, "00000000-0000-0000-0000-000000000000"} {
			none, err := repo.List(ctx, id)
			require.NoError(t, err)
			require.Empty(t, none, "project %q", id)
		}
		_, err = repo.List(ctx, "not-a-uuid")
		require.ErrorIs(t, err, project.ErrNotFound)
	})

	t.Run("one folder per map of a project", func(t *testing.T) {
		again, err := project.NewMapFolder(acme.ID, "clinic", project.AccessEditable, "")
		require.NoError(t, err)
		require.ErrorIs(t, repo.Insert(ctx, again), project.ErrConcurrentUpdate)
		for _, id := range []string{"00000000-0000-0000-0000-000000000000", "not-a-uuid"} {
			orphan, err := project.NewMapFolder(id, "clinic", project.AccessEditable, "")
			require.NoError(t, err)
			require.ErrorIs(t, repo.Insert(ctx, orphan), project.ErrNotFound, "project %q", id)
		}
	})

	t.Run("delete — the folder of the map of the project goes; no folder — nothing", func(t *testing.T) {
		third := newProject(t, "third", "/projects/third")
		require.NoError(t, projects.Insert(ctx, third))
		for _, id := range []string{acme.ID, third.ID} {
			gone, err := project.NewMapFolder(id, "gone", project.AccessEditable, "")
			require.NoError(t, err)
			require.NoError(t, repo.Insert(ctx, gone))
		}
		require.NoError(t, repo.Delete(ctx, acme.ID, "gone"))
		_, err := repo.GetForUpdate(ctx, acme.ID, "gone")
		require.ErrorIs(t, err, project.ErrNotFound)
		_, err = repo.GetForUpdate(ctx, third.ID, "gone")
		require.NoError(t, err, "the folder of the map of another project stays")
		_, err = repo.GetForUpdate(ctx, acme.ID, "clinic")
		require.NoError(t, err, "another folder of the project stays")
		require.NoError(t, repo.Delete(ctx, acme.ID, "gone"), "no folder — nothing")
		require.ErrorIs(t, repo.Delete(ctx, "not-a-uuid", "gone"), project.ErrNotFound)
	})

	t.Run("database failure is not a domain error", func(t *testing.T) {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		require.ErrorIs(t, repo.Delete(canceled, acme.ID, "clinic"), context.Canceled)
		other, err := project.NewMapFolder(acme.ID, "other", project.AccessEditable, "")
		require.NoError(t, err)
		require.ErrorIs(t, repo.Insert(canceled, other), context.Canceled)
		_, err = repo.GetForUpdate(canceled, acme.ID, "clinic")
		require.ErrorIs(t, err, context.Canceled)
		require.NotErrorIs(t, err, project.ErrNotFound)
		require.ErrorIs(t, repo.Update(canceled, clinic), context.Canceled)
		_, err = repo.List(canceled, acme.ID)
		require.ErrorIs(t, err, context.Canceled)
		_, err = repo.ListBehind(canceled)
		require.ErrorIs(t, err, context.Canceled)
		_, err = repo.ListAll(canceled)
		require.ErrorIs(t, err, context.Canceled)
	})
}
