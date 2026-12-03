//go:build integration

package module

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/comment"
	"git.stit.tech/stit-core-app/backend/internal/domain/comment/infra/commentsfile"
	commentpg "git.stit.tech/stit-core-app/backend/internal/domain/comment/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/finding"
	"git.stit.tech/stit-core-app/backend/internal/domain/finding/infra/findingsfile"
	findingpg "git.stit.tech/stit-core-app/backend/internal/domain/finding/infra/postgres"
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
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit"
)

// editDB — обмен на базе: проект acme, карта clinic из форка в памяти загружена, вход — учётная запись «Аналитик».
// Замок строки ждёт до минуты, а не пять секунд пула фикстуры: под нагрузкой гейта запрос, который ждёт замок папки
// за чужой правкой, ждёт её целиком.
type editDB struct {
	pool     *pgxpool.Pool
	uc       *exchange.Usecase
	fork     *memoryFork
	acme     *project.Project
	analyst  string
	at       time.Time
	maps     xpm.MapRepository
	journals journal.JournalRepository
	folders  project.MapFolderRepository
}

// findingsOf — находки карт на базе db.
func findingsOf(db *pgkit.DB, tx pgkit.Transactor) *findingsAdapter {
	return newFindingsAdapter(finding.NewTrusted(finding.TrustedDeps{Findings: findingpg.NewRepository(db), Codec: findingsfile.New(), Tx: tx}))
}

// noBuiltin — встроенных проектов на устройстве нет.
type noBuiltin struct{}

func (noBuiltin) Catalog() project.BuiltinCatalog { return project.BuiltinCatalog{} }

func (noBuiltin) Place(context.Context, string, []string) error { return nil }

func (noBuiltin) Image(string, string) []project.MapFile { return nil }

func newEditDB(t *testing.T, extra ...project.MapFile) *editDB {
	t.Helper()
	pg := testkit.StartPostgres(t, testkit.WithMigrations(sessionpg.Migrations), testkit.WithMigrationsDir(repopath.Migrations()))
	cfg := pg.PoolConfig()
	cfg.LockTimeout = time.Minute
	pool, err := pgkit.NewPool(t.Context(), cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	db, tx := pgkit.NewDB(pool), pgkit.NewPoolTransactor(pool)
	projects, folders := projectpg.NewRepository(db), projectpg.NewMapFolderRepository(db)
	maps, journals, users := xpmpg.NewRepository(db), journalpg.NewRepository(db), userpg.NewRepository(db)
	clinic, err := os.ReadFile(filepath.Join(filepath.Dir(repopath.Migrations()), "test", "fixtures", "strategy", "docs", "xpm", "zapis-k-vrachu", "map.yaml"))
	require.NoError(t, err)
	fork := &memoryFork{files: map[string][]byte{"docs/xpm/clinic/map.yaml": clinic}}
	for _, f := range extra {
		fork.files[f.Name] = f.Data
	}
	acme, err := project.NewProject("acme", "Акме", "/projects/acme")
	require.NoError(t, err)
	require.NoError(t, projects.Insert(context.Background(), acme))
	analyst, err := user.NewUser("analyst@example.com", "hash", "Аналитик", identity.RoleAdmin)
	require.NoError(t, err)
	require.NoError(t, users.Insert(context.Background(), analyst))
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	trusted := project.NewTrusted(project.TrustedDeps{Projects: projects, Folders: folders, Fork: fork, Builtin: noBuiltin{}, Tx: tx})
	maps2 := newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Maps: maps, Codec: mapfile.New()}))
	journals2 := newJournalsAdapter(journal.NewTrusted(journal.TrustedDeps{Journals: journals, Codec: changesfile.New(), Tx: tx}))
	comments := newCommentsAdapter(comment.NewTrusted(comment.TrustedDeps{
		Threads: commentpg.NewRepository(db), Codec: commentsfile.New(), Tx: tx,
	}))
	uc := exchange.NewUsecase(exchange.UsecaseDeps{
		Strategy: newProjectAdapter(trusted), Folders: newProjectAdapter(trusted), Builtin: newBuiltinAdapter(trusted), Maps: maps2, Journals: journals2,
		MapRead: maps2, Journal: journals2, Editor: maps2, Planner: maps2, Changes: journals2, Comments: comments, Threads: comments, Posts: comments, Findings: findingsOf(db, tx), Signatures: newUsersAdapter(user.NewTrusted(user.TrustedDeps{Repo: users})),
		Tx: tx, Clock: clockkit.NewFixed(at), Policy: exchange.NewPolicy(), Log: logkit.Nop(),
	})
	ctx := identitytest.Admin(analyst.ID)
	_, err = uc.LoadProject(ctx, acme.ID)
	require.NoError(t, err)
	return &editDB{pool: pool, uc: uc, fork: fork, acme: acme, analyst: analyst.ID, at: at, maps: maps, journals: journals, folders: folders}
}

// Правка таблицы решений из кабинета, который подписей веток не знает, их не стирает: та же таблица без label и с
// другой ячейкой встаёт с подписями карты — в карте базы и в файле форка.
func TestEditMap_TableKeepsLabels(t *testing.T) {
	t.Parallel()
	db := newEditDB(t)
	table := `{"columns":["Анализы","Оплата"],"rows":[{"cells":["не нужны","—"],"to":"17"},` +
		`{"cells":["нужны","по полису ОМС"],"to":"12.1"},{"cells":["нужны","за деньги"],"to":"11"}]}`

	_, err := db.uc.EditMap(identitytest.Admin(db.analyst), exchange.EditMapInput{
		ProjectID: db.acme.ID, Slug: "clinic", Action: xpm.ActionEdit, Ref: "xpm:trigger:clinic/Т3", Field: "table",
		Value: json.RawMessage(table), Seen: &db.at, RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9b01",
	})

	require.NoError(t, err)
	want := []any{
		map[string]any{"cells": []any{"не нужны", "—"}, "to": "17", "label": "Нет"},
		map[string]any{"cells": []any{"нужны", "по полису ОМС"}, "to": "12.1", "label": "По ОМС"},
		map[string]any{"cells": []any{"нужны", "за деньги"}, "to": "11", "label": "Платно"},
	}
	m, err := db.maps.Get(context.Background(), db.acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, want, decisionRows(t, m.Source, "Т3"))
	db.fork.mu.Lock()
	file := db.fork.files["docs/xpm/clinic/map.yaml"]
	db.fork.mu.Unlock()
	require.Equal(t, want, decisionRows(t, file, "Т3"), "the file of the fork")
}

// decisionRows — строки таблицы решений узла id в файле карты.
func decisionRows(t *testing.T, source []byte, id string) []any {
	t.Helper()
	tree, err := mapfile.New().Tree(source)
	require.NoError(t, err)
	for _, n := range tree["nodes"].([]any) {
		if node := n.(map[string]any); node["id"] == id {
			return node["table"].(map[string]any)["rows"].([]any)
		}
	}
	require.Failf(t, "no node", "%s", id)
	return nil
}

// Правка на базе: карта, начатая файлами, получает перенос с отметкой загрузки и правку с именем учётной записи; повтор
// ключа отдаёт ту же правку, версия впереди журнала и удаление узла, на который ссылаются, — отказ без записей;
// следующая правка ложится без переноса.
func TestEditMap_Database(t *testing.T) {
	t.Parallel()
	db := newEditDB(t)
	uc, fork, acme, ctx, at := db.uc, db.fork, db.acme, identitytest.Admin(db.analyst), db.at
	maps, journals, folders := db.maps, db.journals, db.folders
	add := exchange.EditMapInput{
		ProjectID: acme.ID, Slug: "clinic", Action: xpm.ActionAdd, Ref: "xpm:point:clinic",
		Value: json.RawMessage(`{"lane":"patient","name":"Звонок в клинику"}`), Seen: &at, RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a01",
	}

	got, err := uc.EditMap(ctx, add)

	require.NoError(t, err)
	require.Equal(t, 2, got.Version, "the pull and the edit")
	require.Equal(t, 2, got.N)
	point := json.RawMessage(`{"id":"18","type":"point","lane":"patient","name":"Звонок в клинику"}`)
	require.Equal(t, []exchange.PlacedItem{{
		ChangeItem: exchange.ChangeItem{Ref: "xpm:point:clinic/18", Op: xpm.OpAdd, After: point}, Current: point,
		Behind: &exchange.ChangeStamp{N: 2, By: "Аналитик", At: "2026-01-01T12:00:00Z"},
	}}, got.Items, "the edit is on the map: its place is what it put there")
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
	require.Equal(t, []any{1, 1, project.SyncOK}, []any{loaded[0].Revision, loaded[0].WrittenRevision, loaded[0].Sync},
		"the files caught up with the base right after the edit")
	require.True(t, at.Equal(*loaded[0].WrittenAt))
	require.Equal(t, map[string]string{
		"docs/xpm/clinic/map.yaml": string(m.Source), "docs/xpm/clinic/map.changes.yaml": string(j.Source), "docs/xpm/clinic/map.md": "# clinic\n",
	}, map[string]string{
		"docs/xpm/clinic/map.yaml":         string(fork.files["docs/xpm/clinic/map.yaml"]),
		"docs/xpm/clinic/map.changes.yaml": string(fork.files["docs/xpm/clinic/map.changes.yaml"]),
		"docs/xpm/clinic/map.md":           string(fork.files["docs/xpm/clinic/map.md"]),
	}, "the map, the journal and map.md of the base are in the folder")

	again, err := uc.EditMap(ctx, add)
	require.NoError(t, err)
	require.Equal(t, []any{2, 2, true, 1}, []any{again.N, again.Version, again.Replayed, len(again.Items)})
	require.JSONEq(t, string(got.Items[0].After), string(again.Items[0].After), "the same edit, keys in the order of the base")

	ahead := add
	ahead.Expected, ahead.RequestID = 3, "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a02"
	_, err = uc.EditMap(ctx, ahead)
	require.ErrorIs(t, err, exchange.ErrVersionAhead)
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
	require.Equal(t, exchange.ChangeItem{
		Ref: "xpm:point:clinic/18", Field: "name", Op: xpm.OpChange, Before: json.RawMessage(`"Звонок в клинику"`), After: json.RawMessage(`"Звонок"`),
	}, next.Items[0].ChangeItem)
	late, err := uc.EditMap(ctx, add)
	require.NoError(t, err)
	require.Equal(t, []any{2, 2, true}, []any{late.N, late.Version, late.Replayed},
		"a late replay gives the version right after its edit, not the journal now: the next edit of its author is checked")
	reused := rename
	reused.RequestID = add.RequestID
	_, err = uc.EditMap(ctx, reused)
	require.ErrorIs(t, err, exchange.ErrRequestReused, "the key went to another body")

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

// Файлы правки легли в папку, а их запись оборвалась после переименований и не отметилась у папки: следующая правка
// узнаёт их по выгрузке базы и проходит, её файлы ложатся поверх, папка — в порядке.
func TestEditMap_FilesNotRecorded(t *testing.T) {
	t.Parallel()
	db := newEditDB(t)
	uc, fork, acme, ctx, at := db.uc, db.fork, db.acme, identitytest.Admin(db.analyst), db.at
	fork.broken = errors.New("stopped after the renames")
	add := exchange.EditMapInput{
		ProjectID: acme.ID, Slug: "clinic", Action: xpm.ActionAdd, Ref: "xpm:point:clinic",
		Value: json.RawMessage(`{"lane":"patient","name":"Звонок в клинику"}`), Seen: &at, RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a21",
	}
	first, err := uc.EditMap(ctx, add)
	require.NoError(t, err)
	behind, err := db.folders.List(context.Background(), acme.ID)
	require.NoError(t, err)
	require.Equal(t, []any{1, 0, project.SyncBehind}, []any{behind[0].Revision, behind[0].WrittenRevision, behind[0].Sync},
		"the files are in the folder, the folder does not know it")
	m, err := db.maps.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, string(m.Source), string(fork.files["docs/xpm/clinic/map.yaml"]))

	fork.broken = nil
	rename := exchange.EditMapInput{
		ProjectID: acme.ID, Slug: "clinic", Action: xpm.ActionEdit, Ref: "xpm:point:clinic/18", Field: "name",
		Value: json.RawMessage(`"Звонок"`), Expected: first.Version, Seen: &at, RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a22",
	}
	_, err = uc.EditMap(ctx, rename)

	require.NoError(t, err, "the files the application wrote are not a change outside it")
	folders, err := db.folders.List(context.Background(), acme.ID)
	require.NoError(t, err)
	require.Equal(t, []any{2, 2, project.SyncOK}, []any{folders[0].Revision, folders[0].WrittenRevision, folders[0].Sync})
	m, err = db.maps.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, string(m.Source), string(fork.files["docs/xpm/clinic/map.yaml"]), "the files of the second edit are in the folder")
}

// Два запроса с одним ключом, пока папку карты держит третья транзакция: оба прошли проверку ключа до замка и ждут
// его; первый пишет правку, второй под замком узнаёт ключ и отдаёт ту же правку — без отказа расчёта по карте, где
// правка уже есть, и без второй записи в журнал.
func TestEditMap_ConcurrentReplay(t *testing.T) {
	t.Parallel()
	db := newEditDB(t)
	rename := exchange.EditMapInput{
		ProjectID: db.acme.ID, Slug: "clinic", Action: xpm.ActionEdit, Ref: "xpm:point:clinic/1", Field: "name",
		Value: json.RawMessage(`"Записаться к врачу"`), Seen: &db.at, RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9c01",
	}
	pool := db.pool
	hold, err := pool.Begin(context.Background())
	require.NoError(t, err)
	_, err = hold.Exec(context.Background(), "SELECT 1 FROM map_folders WHERE project_id = $1 FOR UPDATE", db.acme.ID)
	require.NoError(t, err)
	type result struct {
		out *exchange.EditMapOutput
		err error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			out, err := db.uc.EditMap(identitytest.Admin(db.analyst), rename)
			results <- result{out, err}
		}()
	}
	require.Eventually(t, func() bool {
		var waiting int
		err := pool.QueryRow(context.Background(),
			"SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting)
		return err == nil && waiting == 2
	}, time.Minute, 10*time.Millisecond, "both requests wait for the folder lock")

	require.NoError(t, hold.Commit(context.Background()))
	first, second := <-results, <-results

	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.Equal(t, []any{first.out.N, first.out.Version}, []any{second.out.N, second.out.Version})
	require.ElementsMatch(t, []bool{false, true}, []bool{first.out.Replayed, second.out.Replayed})
	require.JSONEq(t, `"Записаться к врачу"`, string(second.out.Items[0].After))
	j, err := db.journals.Get(context.Background(), db.acme.ID, "clinic")
	require.NoError(t, err)
	require.Len(t, j.Changes, 2, "the pull and one edit")
}
