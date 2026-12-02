//go:build integration

package module

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
)

// Лист правок на базе: первая правка ложится переносом и правкой — обе в листе по порядку, правка — с элементом и без
// статуса; с последних — сначала правка; неразобранных нет, отбор по ним пуст; страница — по размеру.
func TestListMapChanges_Database(t *testing.T) {
	t.Parallel()
	db := newEditDB(t)
	uc, acme, ctx, at := db.uc, db.acme, identitytest.Admin(db.analyst), db.at
	_, err := uc.EditMap(ctx, exchange.EditMapInput{
		ProjectID: acme.ID, Slug: "clinic", Action: xpm.ActionEdit, Ref: "xpm:point:clinic/1", Field: "name",
		Value: []byte(`"Записаться онлайн"`), Seen: &at, RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9c31",
	})
	require.NoError(t, err)

	all, err := uc.ListMapChanges(ctx, acme.ID, "clinic", exchange.ChangeFilter{}, paging.Page{})

	require.NoError(t, err)
	require.Equal(t, []any{2, 2, 0}, []any{all.Version, all.Counts.Matched, all.Counts.Pending})
	require.Equal(t, []string{"pull", "edit"}, []string{all.Changes[0].Action, all.Changes[1].Action})
	edit := all.Changes[1]
	require.Equal(t, []any{2, "Аналитик", "", 1}, []any{edit.N, edit.By, edit.State, len(edit.Items)})
	require.Equal(t, []string{"xpm:point:clinic/1", "name", xpm.OpChange}, []string{edit.Items[0].Ref, edit.Items[0].Field, edit.Items[0].Op})
	require.JSONEq(t, `"Записаться онлайн"`, string(edit.Items[0].After))

	newest, err := uc.ListMapChanges(ctx, acme.ID, "clinic", exchange.ChangeFilter{Ref: "xpm:point:clinic/1", Desc: true},
		paging.Page{Number: 1, Size: 1})
	require.NoError(t, err)
	require.Equal(t, []any{1, 2}, []any{len(newest.Changes), newest.Changes[0].N})
	pending, err := uc.ListMapChanges(ctx, acme.ID, "clinic", exchange.ChangeFilter{States: []string{"допущение", "столкновение"}},
		paging.Page{})
	require.NoError(t, err)
	require.Equal(t, []any{0, 0}, []any{pending.Counts.Matched, len(pending.Changes)})
	_, err = uc.ListMapChanges(ctx, acme.ID, "atlas", exchange.ChangeFilter{}, paging.Page{})
	require.ErrorIs(t, err, exchange.ErrMapNotFound)
}
