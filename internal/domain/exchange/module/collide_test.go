//go:build integration

package module

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
)

// Столкновение на базе: правка на устаревшем виде в месте, которое поменяли после, ложится столкновением — карта та же,
// в журнале и файле правок — статус, у элемента — что на карте сейчас и чья это правка; элемент держит разбор: свежая
// правка его — отказ. Подтверждение ставит пришедшее, у столкновения — статус и разбор; повтор ключа отдаёт тот же
// разбор, другой ключ — отказ. Пришедшее, которое уже на карте, столкновения не даёт: правка ничего не меняет.
func TestEditMap_Collision(t *testing.T) {
	t.Parallel()
	db := newEditDB(t)
	uc, fork, acme, ctx, at := db.uc, db.fork, db.acme, identitytest.Admin(db.analyst), db.at
	rename := func(expected int, name, requestID string) (*exchange.EditMapOutput, error) {
		return uc.EditMap(ctx, exchange.EditMapInput{
			ProjectID: acme.ID, Slug: "clinic", Action: xpm.ActionEdit, Ref: "xpm:point:clinic/1", Field: "name",
			Value: json.RawMessage(strconv.Quote(name)), Expected: expected, Seen: &at, RequestID: requestID,
		})
	}
	first, err := rename(0, "Записаться", "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9d01")
	require.NoError(t, err)
	require.Equal(t, 2, first.Version, "the pull and the edit")

	got, err := rename(0, "Записаться к врачу", "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9d02")

	require.NoError(t, err)
	require.Equal(t, []any{3, 3, "столкновение"}, []any{got.N, got.Version, got.State})
	require.Equal(t, []exchange.PlacedItem{{
		ChangeItem: exchange.ChangeItem{
			Ref: "xpm:point:clinic/1", Field: "name", Op: xpm.OpChange, Before: json.RawMessage(`"Хочу к врачу!"`),
			After: json.RawMessage(`"Записаться к врачу"`),
		},
		Current: json.RawMessage(`"Записаться"`), Behind: &exchange.ChangeStamp{N: 2, By: "Аналитик", At: "2026-01-01T12:00:00Z"},
	}}, got.Items, "what the author saw, what came and what is on the map")
	m, err := db.maps.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Contains(t, string(m.Source), "name: Записаться\n", "a collision leaves the map")
	require.Contains(t, string(fork.files["docs/xpm/clinic/map.changes.yaml"]), "state: столкновение")
	_, err = rename(3, "Записаться снова", "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9d03")
	require.ErrorIs(t, err, exchange.ErrElementLocked, "only the decision changes the element of a collision")
	view, err := uc.GetMap(ctx, acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, []string{"xpm:point:clinic/1"}, view.Locked)
	require.Equal(t, got.Items, view.Pending[0].Items, "the pending collision shows the same places")

	decide := exchange.DecideMapInput{ProjectID: acme.ID, Slug: "clinic", N: 3, Decision: "confirm", Seen: &at, RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9d04"}
	decided, err := uc.DecideMapChange(ctx, decide)

	require.NoError(t, err)
	require.Equal(t, []any{4, 4, 3, "подтверждено"}, []any{decided.Change.N, decided.Change.Version, decided.Decided, decided.State})
	require.Equal(t, exchange.ChangeItem{
		Ref: "xpm:point:clinic/1", Field: "name", Op: xpm.OpChange, Before: json.RawMessage(`"Записаться"`),
		After: json.RawMessage(`"Записаться к врачу"`),
	}, decided.Change.Items[0].ChangeItem, "the confirm puts what came over what was on the map")
	m, err = db.maps.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Contains(t, string(m.Source), "name: Записаться к врачу\n")
	j, err := db.journals.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, journal.StateConfirmed, j.Changes[2].State)
	require.Equal(t, &journal.Decision{N: 4, By: "Аналитик", At: "2026-01-01T12:00:00Z"}, j.Changes[2].Decided)
	require.Equal(t, []string{"confirm", ""}, []string{j.Changes[3].Action, j.Changes[3].State})
	require.Contains(t, string(fork.files["docs/xpm/clinic/map.changes.yaml"]), "state: подтверждено")
	again, err := uc.DecideMapChange(ctx, decide)
	require.NoError(t, err)
	require.Equal(t, []any{4, true}, []any{again.Change.N, again.Change.Replayed})
	decide.RequestID = "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9d05"
	_, err = uc.DecideMapChange(ctx, decide)
	require.ErrorIs(t, err, exchange.ErrChangeDecided)

	_, err = rename(2, "Записаться к врачу", "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9d06")
	require.ErrorIs(t, err, exchange.ErrNothingChanged, "what came is on the map already")
	same, err := db.journals.Get(context.Background(), acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, j.Version(), same.Version(), "nothing is recorded")
}
