//go:build integration

package module

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
)

// states — состояние записи каждого файла дерева по имени.
func states(t *testing.T, v *exchange.MapFilesView) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, g := range v.Groups {
		for _, f := range g.Files {
			out[f.Name] = f.State
		}
	}
	return out
}

// Файлы карты на базе: после загрузки файл слоя записан, остальных нет; правка пишет файлы — файл правок записан, у
// map.md отпечатка нет; файл слоя, изменённый мимо кабинета, — изменён, и папка тоже; текст — как на диске.
func TestListMapFiles_Database(t *testing.T) {
	t.Parallel()
	db := newEditDB(t)
	uc, fork, acme, ctx, at := db.uc, db.fork, db.acme, identitytest.Admin(db.analyst), db.at

	view, err := uc.ListMapFiles(ctx, acme.ID, "clinic")

	require.NoError(t, err)
	require.Equal(t, []any{"/projects/acme", "ok", []string{exchange.GroupMap, exchange.GroupPrep}},
		[]any{view.Root, view.Folder.Sync, []string{view.Groups[0].ID, view.Groups[1].ID}})
	missing := map[string]string{
		"map.md": "missing", "map.comments.yaml": "missing", "map.changes.yaml": "missing", "map.marks.yaml": "missing",
		"map.findings.yaml": "missing", "prep.yaml": "missing", "transcripts.yaml": "missing",
	}
	want := map[string]string{"map.yaml": "written"}
	for name, state := range missing {
		want[name] = state
	}
	require.Equal(t, want, states(t, view))
	layer := view.Groups[0].Files[0]
	require.Equal(t, []any{int64(len(fork.files["docs/xpm/clinic/map.yaml"])), memoryModTime}, []any{*layer.Size, *layer.Modified})

	_, err = uc.EditMap(ctx, exchange.EditMapInput{
		ProjectID: acme.ID, Slug: "clinic", Action: xpm.ActionEdit, Ref: "xpm:point:clinic/1", Field: "name",
		Value: []byte(`"Записаться онлайн"`), Seen: &at, RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9c21",
	})
	require.NoError(t, err)
	view, err = uc.ListMapFiles(ctx, acme.ID, "clinic")
	require.NoError(t, err)
	got := states(t, view)
	require.Equal(t, []string{"written", "unchecked", "written"}, []string{got["map.yaml"], got["map.md"], got["map.changes.yaml"]})

	editFiles(fork, "Записаться онлайн", "Записаться по телефону", "")
	view, err = uc.ListMapFiles(ctx, acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, []string{"changed", "changed"}, []string{states(t, view)["map.yaml"], view.Folder.Sync})
	file, err := uc.GetMapFile(ctx, acme.ID, "clinic", "map.yaml")
	require.NoError(t, err)
	require.Equal(t, string(fork.files["docs/xpm/clinic/map.yaml"]), file.Text)
	require.Equal(t, exchange.FileChanged, file.State)
}

// Папка карты закрыта для записи — так и видно в папке: правка ложится в базу, а файлы ждут записи; запись открыли —
// следующая правка догоняет файлы.
func TestFilesWrite_Database(t *testing.T) {
	t.Parallel()
	db := newEditDB(t)
	uc, fork, acme, ctx, at := db.uc, db.fork, db.acme, identitytest.Admin(db.analyst), db.at
	folder := func() []string {
		t.Helper()
		view, err := uc.ListMapFiles(ctx, acme.ID, "clinic")
		require.NoError(t, err)
		return []string{view.Folder.FilesWrite, view.Folder.Sync, states(t, view)["map.yaml"]}
	}
	shut := func(closed bool) {
		fork.mu.Lock()
		defer fork.mu.Unlock()
		fork.shut = closed
	}
	rename := func(name, key string, expected int) int {
		t.Helper()
		out, err := uc.EditMap(ctx, exchange.EditMapInput{
			ProjectID: acme.ID, Slug: "clinic", Action: xpm.ActionEdit, Ref: "xpm:point:clinic/1", Field: "name",
			Value: []byte(`"` + name + `"`), Expected: expected, Seen: &at, RequestID: key,
		})
		require.NoError(t, err, "a closed folder keeps the edit")
		return out.Version
	}
	require.Equal(t, []string{"open", "ok", "written"}, folder())

	shut(true)
	version := rename("Записаться онлайн", "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9c31", 0)
	require.Equal(t, []string{"closed", "behind", "behind"}, folder())

	shut(false)
	require.Equal(t, []string{"open", "behind", "behind"}, folder())
	rename("Записаться по телефону", "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9c32", version)
	require.Equal(t, []string{"open", "ok", "written"}, folder())
}
