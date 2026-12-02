//go:build integration

package module

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
)

// editFiles — файлы карты clinic на другом компьютере: в файле слоя old заменено на repl, файл правок дописан хвостом tail.
func editFiles(f *memoryFork, old, repl, tail string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files["docs/xpm/clinic/map.yaml"] = bytes.Replace(f.files["docs/xpm/clinic/map.yaml"], []byte(old), []byte(repl), 1)
	f.files["docs/xpm/clinic/map.changes.yaml"] = append(bytes.Clone(f.files["docs/xpm/clinic/map.changes.yaml"]), tail...)
}

// Загрузка на базе: на другом компьютере дописали правку и в карту, и в журнал — показ называет её новой, без переноса и
// потерь; подтверждение кладёт журнал и карту файлов в базу, у папки — отметка с подписью; повтор — без изменений;
// следующая правка ложится поверх загруженного журнала без переноса.
func TestLoadMapFolder_Database(t *testing.T) {
	t.Parallel()
	db := newEditDB(t)
	uc, fork, acme, ctx, at := db.uc, db.fork, db.acme, identitytest.Admin(db.analyst), db.at
	add := exchange.EditMapInput{
		ProjectID: acme.ID, Slug: "clinic", Action: xpm.ActionAdd, Ref: "xpm:point:clinic",
		Value: json.RawMessage(`{"lane":"patient","name":"Звонок в клинику"}`), Seen: &at, RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9c01",
	}
	_, err := uc.EditMap(ctx, add)
	require.NoError(t, err)
	editFiles(fork, "name: Звонок в клинику", "name: Звонок пациенту", "  - n: 3\n    at: \"2026-01-02T09:00:00Z\"\n    by: Другой\n"+
		"    action: edit\n    items:\n      - {ref: \"xpm:point:clinic/18\", field: name, op: изменение, before: Звонок в клинику, after: Звонок пациенту}\n")
	in := exchange.LoadMapFolderInput{ProjectID: acme.ID, Slug: "clinic"}

	shown, err := uc.LoadMapFolder(ctx, in)

	require.NoError(t, err)
	require.Equal(t, []any{exchange.PlanLoad, []int{3}, []int{}}, []any{shown.Case, shown.New, shown.ChangedInside})
	require.Empty(t, shown.Transfer, "the journal of the files explains their map")
	require.Empty(t, shown.Losses)
	in.Confirm, in.Seen = true, shown.Files
	done, err := uc.LoadMapFolder(ctx, in)
	require.NoError(t, err)
	require.Equal(t, &exchange.Stamp{By: "Аналитик", At: at}, done.Loaded)
	j, err := db.journals.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, []any{3, "Другой", string(fork.files["docs/xpm/clinic/map.changes.yaml"])}, []any{len(j.Changes), j.Changes[2].By, string(j.Source)})
	m, err := db.maps.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, string(fork.files["docs/xpm/clinic/map.yaml"]), string(m.Source))
	folders, err := db.folders.List(context.Background(), acme.ID)
	require.NoError(t, err)
	require.Equal(t, []any{"Аналитик", project.SyncOK}, []any{folders[0].Loaded.By, folders[0].Sync})
	require.True(t, at.Equal(folders[0].Loaded.At), "the stamp of this load")

	again, err := uc.LoadMapFolder(ctx, exchange.LoadMapFolderInput{ProjectID: acme.ID, Slug: "clinic"})
	require.NoError(t, err)
	require.Equal(t, exchange.PlanUnchanged, again.Case, "the same files load nothing")
	next := add
	next.Value, next.Expected, next.RequestID = json.RawMessage(`{"lane":"patient","name":"Ещё звонок"}`), 3, "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9c02"
	got, err := uc.EditMap(ctx, next)
	require.NoError(t, err)
	require.Equal(t, 4, got.Version, "on top of the loaded journal, no pull")
}

// Карту изменили руками мимо журнала: показ — «загрузить или перезаписать» с переносом поля; после загрузки перенос
// ложится в журнал правкой pull с отметкой загрузки перед следующей правкой.
func TestLoadMapFolder_Transfer(t *testing.T) {
	t.Parallel()
	db := newEditDB(t)
	uc, fork, acme, ctx, at := db.uc, db.fork, db.acme, identitytest.Admin(db.analyst), db.at
	add := exchange.EditMapInput{
		ProjectID: acme.ID, Slug: "clinic", Action: xpm.ActionAdd, Ref: "xpm:point:clinic",
		Value: json.RawMessage(`{"lane":"patient","name":"Звонок в клинику"}`), Seen: &at, RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9c11",
	}
	_, err := uc.EditMap(ctx, add)
	require.NoError(t, err)
	editFiles(fork, "name: Звонок в клинику", "name: Звонок руками", "")

	shown, err := uc.LoadMapFolder(ctx, exchange.LoadMapFolderInput{ProjectID: acme.ID, Slug: "clinic"})

	require.NoError(t, err)
	require.Equal(t, exchange.PlanEither, shown.Case)
	require.Equal(t, []exchange.ChangeItem{{
		Ref: "xpm:point:clinic/18", Field: "name", Op: xpm.OpChange, Before: json.RawMessage(`"Звонок в клинику"`), After: json.RawMessage(`"Звонок руками"`),
	}}, shown.Transfer)
	_, err = uc.LoadMapFolder(ctx, exchange.LoadMapFolderInput{ProjectID: acme.ID, Slug: "clinic", Confirm: true, Seen: shown.Files})
	require.NoError(t, err)
	next := add
	next.Value, next.Expected, next.RequestID = json.RawMessage(`{"lane":"patient","name":"Ещё звонок"}`), 2, "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9c12"
	got, err := uc.EditMap(ctx, next)
	require.NoError(t, err)
	require.Equal(t, 4, got.Version, "the pull and the edit")
	j, err := db.journals.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, []string{"pull", "Аналитик", "2026-01-01T12:00:00Z"}, []string{j.Changes[2].Action, j.Changes[2].By, j.Changes[2].At})
}
