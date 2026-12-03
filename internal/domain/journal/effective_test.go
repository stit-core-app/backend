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

// Действуют правки человека и переноса, правки агента — подтверждённые и неразобранные — и confirm столкновения; не
// действуют столкновение, отклонённая правка, reject и confirm допущения — след, а у неразобранной правки агента —
// удаление элемента, не поля.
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
		change(1, "агент", "pull", "", pull...),
		resolvedAs(change(2, "агент", "rename", "", agent...), journal.StateConfirmed, 3, ""),
		change(3, "Аналитик", "confirm", "", agent...),
		resolvedAs(change(4, "Врач", "edit", "", confirm...), journal.StateConfirmed, 5, ""),
		change(5, "Аналитик", "confirm", "", confirm...),
		resolvedAs(change(6, "агент", "add-node", "", item("xpm:point:s/4", "", journal.OpAdd)), journal.StateRejected, 7, ""),
		change(7, "Аналитик", "reject", "", item("xpm:point:s/4", "", journal.OpRemove)),
		change(8, "агент", "remove-node", journal.StateAssumed, pending...),
		change(9, "Аналитик", "rename", journal.StateCollision, item("xpm:point:s/1", "name", journal.OpChange)),
	}}

	got := j.Effective()

	require.Equal(t, []journal.Item{pull[0], pull[1], agent[0], agent[1], confirm[0], pending[1], pending[2]}, got)
	require.Empty(t, (&journal.Journal{}).Effective())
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
