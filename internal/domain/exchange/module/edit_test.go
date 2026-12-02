//go:build integration

package module

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal/infra/changesfile"
	journalpg "git.stit.tech/stit-core-app/backend/internal/domain/journal/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	projectpg "git.stit.tech/stit-core-app/backend/internal/domain/project/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/domain/user"
	userpg "git.stit.tech/stit-core-app/backend/internal/domain/user/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/mapfile"
	xpmpg "git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/internal/testkit/repopath"
	sessionpg "git.stit.tech/stit-core/golibinfra/authnkit/session/pgstore"
	"git.stit.tech/stit-core/golibinfra/clockkit"
	"git.stit.tech/stit-core/golibinfra/logkit"
	"git.stit.tech/stit-core/golibinfra/testkit"
)

// Правка на базе: карта, начатая файлами, получает перенос с отметкой загрузки и правку с именем учётной записи; повтор
// ключа отдаёт ту же правку, устаревшая версия и удаление узла, на который ссылаются, — отказ без записей; следующая
// правка ложится без переноса.
func TestEditMap_Database(t *testing.T) {
	t.Parallel()
	pg := testkit.StartPostgres(t, testkit.WithMigrations(sessionpg.Migrations), testkit.WithMigrationsDir(repopath.Migrations()))
	tx := pg.Transactor(t)
	projects, folders := projectpg.NewRepository(pg.DB(t)), projectpg.NewMapFolderRepository(pg.DB(t))
	maps, journals, users := xpmpg.NewRepository(pg.DB(t)), journalpg.NewRepository(pg.DB(t)), userpg.NewRepository(pg.DB(t))
	clinic, err := os.ReadFile(filepath.Join(filepath.Dir(repopath.Migrations()), "test", "fixtures", "strategy", "docs", "xpm", "clinic", "map.yaml"))
	require.NoError(t, err)
	fork := &memoryFork{files: map[string][]byte{"docs/xpm/clinic/map.yaml": clinic}}
	acme, err := project.NewProject("acme", "Акме", "/projects/acme")
	require.NoError(t, err)
	require.NoError(t, projects.Insert(context.Background(), acme))
	analyst, err := user.NewUser("analyst@example.com", "hash", "Аналитик", identity.RoleAdmin)
	require.NoError(t, err)
	require.NoError(t, users.Insert(context.Background(), analyst))
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	trusted := project.NewTrusted(project.TrustedDeps{Projects: projects, Folders: folders, Fork: fork, Tx: tx})
	maps2 := newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Maps: maps, Codec: mapfile.New()}))
	journals2 := newJournalsAdapter(journal.NewTrusted(journal.TrustedDeps{Journals: journals, Codec: changesfile.New(), Tx: tx}))
	uc := exchange.NewUsecase(exchange.UsecaseDeps{
		Strategy: newProjectAdapter(trusted), Folders: newProjectAdapter(trusted), Maps: maps2, Journals: journals2,
		Editor: maps2, Changes: journals2, Signatures: newUsersAdapter(user.NewTrusted(user.TrustedDeps{Repo: users})),
		Tx: tx, Clock: clockkit.NewFixed(at), Policy: exchange.NewPolicy(), Log: logkit.Nop(),
	})
	ctx := identitytest.Admin(analyst.ID)
	_, err = uc.LoadProject(ctx, acme.ID)
	require.NoError(t, err)
	add := exchange.EditMapInput{
		ProjectID: acme.ID, Slug: "clinic", Action: xpm.ActionAdd, Ref: "xpm:point:clinic",
		Value: json.RawMessage(`{"lane":"patient","name":"Звонок в клинику"}`), Seen: &at, RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a01",
	}

	got, err := uc.EditMap(ctx, add)

	require.NoError(t, err)
	require.Equal(t, 2, got.Version, "the pull and the edit")
	require.Equal(t, 2, got.N)
	require.Equal(t, []exchange.ChangeItem{{
		Ref: "xpm:point:clinic/18", Op: xpm.OpAdd, After: json.RawMessage(`{"id":"18","type":"point","lane":"patient","name":"Звонок в клинику"}`),
	}}, got.Items)
	j, err := journals.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Len(t, j.Changes, 2)
	require.Equal(t, []string{"pull", "агент", "2026-01-01T12:00:00Z"}, []string{j.Changes[0].Action, j.Changes[0].By, j.Changes[0].At})
	require.Equal(t, []string{"add", "Аналитик", "2026-01-01T12:00:00Z"}, []string{j.Changes[1].Action, j.Changes[1].By, j.Changes[1].At})
	require.Contains(t, string(j.Source), "action: pull", "the changes file grows with the journal")
	m, err := maps.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Contains(t, string(m.Source), "name: Звонок в клинику")
	require.Equal(t, [][]project.MapFile{{
		{Name: "docs/xpm/clinic/map.yaml", Data: m.Source}, {Name: "docs/xpm/clinic/map.changes.yaml", Data: j.Source},
	}}, fork.edited, "the utility checks the map and the journal of the edit")
	loaded, err := folders.List(context.Background(), acme.ID)
	require.NoError(t, err)
	require.Equal(t, 1, loaded[0].Revision)

	again, err := uc.EditMap(ctx, add)
	require.NoError(t, err)
	require.Equal(t, []any{2, 2, true, 1}, []any{again.N, again.Version, again.Replayed, len(again.Items)})
	require.JSONEq(t, string(got.Items[0].After), string(again.Items[0].After), "the same edit, keys in the order of the base")

	stale := add
	stale.RequestID = "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a02"
	_, err = uc.EditMap(ctx, stale)
	require.ErrorIs(t, err, exchange.ErrStaleVersion)
	remove := exchange.EditMapInput{
		ProjectID: acme.ID, Slug: "clinic", Action: xpm.ActionRemove, Ref: "xpm:point:clinic/17", Expected: 2, Seen: &at,
		RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a03",
	}
	_, err = uc.EditMap(ctx, remove)
	require.ErrorIs(t, err, exchange.ErrBrokenReference)
	same, err := journals.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, j, same, "a refused edit leaves the journal")

	rename := exchange.EditMapInput{
		ProjectID: acme.ID, Slug: "clinic", Action: xpm.ActionEdit, Ref: "xpm:point:clinic/18", Field: "name",
		Value: json.RawMessage(`"Звонок"`), Expected: 2, Seen: &at, RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a04",
	}
	next, err := uc.EditMap(ctx, rename)
	require.NoError(t, err)
	require.Equal(t, 3, next.Version, "the journal explains the map: no pull")
	require.Equal(t, []exchange.ChangeItem{{
		Ref: "xpm:point:clinic/18", Field: "name", Op: xpm.OpChange, Before: json.RawMessage(`"Звонок в клинику"`), After: json.RawMessage(`"Звонок"`),
	}}, next.Items)

	steps := []struct {
		action, ref, value string
		want               int
	}{
		{xpm.ActionConnect, "xpm:map:clinic", `{"from":"18","to":"1","type":"ток"}`, 1},
		{xpm.ActionMove, "xpm:point:clinic/18", `{"lane":"admin","at":3}`, 2},
		{xpm.ActionMove, "xpm:lane:clinic/lab", `null`, 1},
		{xpm.ActionAdd, "xpm:lane:clinic", `{"name":"Медсестра","kind":"актор"}`, 1},
	}
	for i, st := range steps {
		got, err := uc.EditMap(ctx, exchange.EditMapInput{
			ProjectID: acme.ID, Slug: "clinic", Action: st.action, Ref: st.ref, Value: json.RawMessage(st.value), Expected: 3 + i, Seen: &at,
			RequestID: fmt.Sprintf("0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9b%02d", i),
		})
		require.NoError(t, err, st.action)
		require.Equal(t, []int{4 + i, st.want}, []int{got.Version, len(got.Items)}, st.action)
	}
	m, err = maps.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Contains(t, string(m.Source), "- id: medsestra", "a new lane gets its name in latin")
	require.Contains(t, string(m.Source), "{from: \"18\", to: \"1\", type: ток}")
	require.Less(t, strings.Index(string(m.Source), "- id: lab"), strings.Index(string(m.Source), "- id: patient"), "lab goes first")

	undo := exchange.EditMapInput{
		ProjectID: acme.ID, Slug: "clinic", Action: xpm.ActionUndo, Ref: "xpm:map:clinic", Value: json.RawMessage(`6`), Expected: 7, Seen: &at,
		RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a05",
	}
	_, err = uc.EditMap(ctx, undo)
	require.ErrorIs(t, err, exchange.ErrUndoUnavailable, "only the last own edit")
	undo.Value = json.RawMessage(`7`)
	back, err := uc.EditMap(ctx, undo)
	require.NoError(t, err)
	require.Equal(t, []any{8, xpm.OpRemove, "xpm:lane:clinic/medsestra"}, []any{back.Version, back.Items[0].Op, back.Items[0].Ref})
	m, err = maps.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.NotContains(t, string(m.Source), "medsestra")
	j, err = journals.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, []string{"undo", "Аналитик"}, []string{j.Changes[7].Action, j.Changes[7].By})

	fork.refuse = true
	rename.Expected, rename.Value, rename.RequestID = 8, json.RawMessage(`"Звонок пациента"`), "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a06"
	_, err = uc.EditMap(ctx, rename)
	require.ErrorIs(t, err, exchange.ErrEditCheckFailed)
	refused, err := journals.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, j, refused, "a refused check leaves the journal")
	kept, err := maps.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, m.Source, kept.Source, "and the map")
}
