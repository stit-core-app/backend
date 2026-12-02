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
