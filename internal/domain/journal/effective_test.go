package journal_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
)

func item(ref, field, op string) journal.Item {
	it := journal.Item{Ref: ref, Field: field, Op: op}
	if op != journal.OpAdd {
		it.Before = json.RawMessage(`"до"`)
	}
	if op != journal.OpRemove {
		it.After = json.RawMessage(`"после"`)
	}
	return it
}

// Действуют правки человека и переноса, правки агента — подтверждённые и неразобранные — и confirm; не действуют
// столкновение, отклонённая правка и reject, а у неразобранной правки агента — удаление элемента, не поля.
func TestJournal_Effective(t *testing.T) {
	t.Parallel()
	pull := []journal.Item{item("xpm:point:s/1", "", journal.OpAdd), item("xpm:point:s/2", "", journal.OpAdd)}
	agent := []journal.Item{item("xpm:point:s/1", "name", journal.OpChange), item("xpm:point:s/3", "", journal.OpRemove)}
	confirm := []journal.Item{item("xpm:point:s/1", "claim", journal.OpChange)}
	pending := []journal.Item{
		item("xpm:point:s/2", "", journal.OpRemove), item("xpm:point:s/1", "note", journal.OpChange),
		item("xpm:point:s/1", "role", journal.OpRemove),
	}
	j := &journal.Journal{Changes: []journal.Change{
		{N: 1, Action: "pull", Items: pull},
		{N: 2, Action: "rename", State: journal.StateConfirmed, Items: agent},
		{N: 3, Action: "confirm", Items: confirm},
		{N: 4, Action: "add-node", State: journal.StateRejected, Items: []journal.Item{item("xpm:point:s/4", "", journal.OpAdd)}},
		{N: 5, Action: "reject", Items: []journal.Item{item("xpm:point:s/4", "", journal.OpRemove)}},
		{N: 6, Action: "remove-node", State: journal.StateAssumed, Items: pending},
		{N: 7, Action: "rename", State: journal.StateCollision, Items: []journal.Item{item("xpm:point:s/1", "name", journal.OpChange)}},
	}}

	got := j.Effective()

	require.Equal(t, []journal.Item{pull[0], pull[1], agent[0], agent[1], confirm[0], pending[1], pending[2]}, got)
	require.Empty(t, (&journal.Journal{}).Effective())
}

// Последняя правка автора — его правка без статуса: отмена тоже; перенос из файлов, разбор, правки агента и других
// людей — не его. Своих правок нет — nil.
func TestJournal_LastBy(t *testing.T) {
	t.Parallel()
	own := journal.Change{N: 2, By: "Аналитик", Action: "edit", Items: []journal.Item{item("xpm:point:s/1", "name", journal.OpChange)}}
	undo := journal.Change{N: 3, By: "Аналитик", Action: "undo", Items: []journal.Item{item("xpm:point:s/1", "name", journal.OpChange)}}
	later := []journal.Change{
		{N: 4, By: "Аналитик", Action: "pull"},
		{N: 5, By: "Аналитик", Action: "confirm"},
		{N: 6, By: "Аналитик", Action: "reject"},
		{N: 7, By: "Аналитик", Action: "edit", State: journal.StateAssumed},
		{N: 8, By: "Врач", Action: "edit"},
	}
	tests := []struct {
		name    string
		changes []journal.Change
		by      string
		want    *journal.Change
	}{
		{"the last own edit", append([]journal.Change{{N: 1, By: "Аналитик", Action: "add"}, own}, later...), "Аналитик", &own},
		{"an undo is an edit too", append([]journal.Change{own, undo}, later...), "Аналитик", &undo},
		{"another author", append([]journal.Change{own}, later...), "Врач", &later[4]},
		{"no own edits", later[:4], "Аналитик", nil},
		{"an empty journal", nil, "Аналитик", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := (&journal.Journal{Changes: tc.changes}).LastBy(tc.by)

			require.Equal(t, tc.want, got)
		})
	}
}

// Допущение, подтверждённое до версии, действует с формулировками допущения, подтверждёнными разбором: состояние, подпись
// и время разбора, origin прежний; числа — как написаны. Подтверждённая раньше формулировка, значение без формулировок
// и удаление — как есть; до разбора и в журнале формулировки — как их написал агент.
func TestJournal_EffectiveAt_ConfirmedClaims(t *testing.T) {
	t.Parallel()
	claim := func(state, by string) string {
		return `{"state":"` + state + `","by":"` + by + `","at":"2026-12-02T11:00:00Z","origin":"агент"}`
	}
	linked := journal.Item{Ref: "xpm:point:s/1", Op: journal.OpAdd, After: json.RawMessage(`{"id":"1","refs":[` +
		`{"ref":"xpm:point:s/2","claim":` + claim(journal.StateAssumed, "агент") + `},` +
		`{"ref":"xpm:point:s/3","claim":` + claim(journal.StateAssumed, "агент") + `},` +
		`{"ref":"xpm:point:s/4","claim":` + claim(journal.StateConfirmed, "Врач") + `}],"size":1.50}`)}
	plain := item("xpm:point:s/5", "name", journal.OpChange)
	gone := item("xpm:point:s/6", "", journal.OpRemove)
	j := &journal.Journal{Changes: []journal.Change{
		resolvedAs(change(1, "агент", "add", "", linked, plain, gone), journal.StateConfirmed, 2, ""),
		change(2, "Аналитик", "confirm", "", linked, plain, gone),
	}}

	got := j.EffectiveAt(2)

	confirmed := `{"state":"подтверждено","by":"Аналитик","at":"2026-12-02T13:00:00Z","origin":"агент"}`
	require.Len(t, got, 3)
	require.JSONEq(t, `{"id":"1","refs":[{"ref":"xpm:point:s/2","claim":`+confirmed+`},{"ref":"xpm:point:s/3","claim":`+confirmed+`},`+
		`{"ref":"xpm:point:s/4","claim":`+claim(journal.StateConfirmed, "Врач")+`}],"size":1.50}`, string(got[0].After))
	require.Contains(t, string(got[0].After), "1.50", "numbers stay as written")
	require.Equal(t, []journal.Item{plain, gone}, got[1:])
	require.Equal(t, []journal.Item{linked, plain}, j.EffectiveAt(1), "before the decision the claims are assumptions")
	require.Equal(t, []journal.Item{linked, plain, gone}, j.Changes[0].Items, "the journal keeps what the agent wrote")
}
