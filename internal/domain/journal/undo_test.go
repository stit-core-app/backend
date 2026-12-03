package journal_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
)

// Отмена своего разбора возвращает разобранную правку к прежнему статусу — по decided.from, а без него по автору — и
// снимает разбор; отмена правки, чужого разбора, не отмена и отмена без своих правок ничего не открывают.
func TestJournal_Reopen(t *testing.T) {
	t.Parallel()
	name := item("xpm:point:s/1", "name", journal.OpChange)
	pull := change(1, "агент", "pull", "", item("xpm:point:s/1", "", journal.OpAdd))
	tests := []struct {
		name    string
		changes []journal.Change
		want    *journal.Change
	}{
		{"an undo of a confirm of a collision", []journal.Change{
			pull, resolvedAs(change(2, "Врач", "edit", "", name), journal.StateConfirmed, 3, ""),
			change(3, "Аналитик", "confirm", "", name), change(4, "Аналитик", "undo", "", name),
		}, &journal.Change{
			N: 2, At: "2026-12-02T12:00:00Z", By: "Врач", Action: "edit", State: journal.StateCollision,
			Refs: []string{"xpm:point:s/1"}, Items: []journal.Item{name},
		}},
		{"an undo of a reject of an assumption", []journal.Change{
			pull, resolvedAs(change(2, "агент", "rename", "", name), journal.StateRejected, 3, ""),
			change(3, "Аналитик", "reject", "", name), change(4, "агент", "pull", "", name), change(5, "Аналитик", "undo", "", name),
		}, &journal.Change{
			N: 2, At: "2026-12-02T12:00:00Z", By: "агент", Action: "rename", State: journal.StateAssumed,
			Refs: []string{"xpm:point:s/1"}, Items: []journal.Item{name},
		}},
		{"decided.from tells the prior state", []journal.Change{
			pull, resolvedAs(change(2, "Врач", "edit", "", name), journal.StateConfirmed, 3, journal.StateAssumed),
			change(3, "Аналитик", "confirm", "", name), change(4, "Аналитик", "undo", "", name),
		}, &journal.Change{
			N: 2, At: "2026-12-02T12:00:00Z", By: "Врач", Action: "edit", State: journal.StateAssumed,
			Refs: []string{"xpm:point:s/1"}, Items: []journal.Item{name},
		}},
		{"an undo of an edit", []journal.Change{
			pull, change(2, "Аналитик", "edit", "", name), change(3, "Аналитик", "undo", "", name),
		}, nil},
		{"not an undo", []journal.Change{
			pull, resolvedAs(change(2, "Врач", "edit", "", name), journal.StateConfirmed, 3, ""),
			change(3, "Аналитик", "confirm", "", name), change(4, "Аналитик", "edit", "", name),
		}, nil},
		{"a decision of another person", []journal.Change{
			pull, resolvedAs(change(2, "Врач", "edit", "", name), journal.StateConfirmed, 3, ""),
			change(3, "Врач", "confirm", "", name), change(4, "Аналитик", "undo", "", name),
		}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			j := &journal.Journal{Changes: tc.changes}
			before := append([]journal.Change{}, tc.changes...)

			got := j.Reopen(j.Changes[len(j.Changes)-1])

			require.Equal(t, tc.want, got)
			if tc.want == nil {
				require.Equal(t, before, j.Changes, "nothing reopens")
				return
			}
			require.Equal(t, *tc.want, j.Changes[tc.want.N-1], "the journal reopens the change")
		})
	}
}

// Действующие правки после отмены разбора: разобранная правка снова неразобранная, разбор карту не ведёт — reject
// допущения возвращает его значения, confirm столкновения уносит пришедшее. Журнал тот же; не разбор и разбор, который
// уже отменили, — nil.
func TestJournal_Undone(t *testing.T) {
	t.Parallel()
	name := item("xpm:point:s/1", "name", journal.OpChange)
	note := item("xpm:point:s/1", "note", journal.OpChange)
	pull := change(1, "агент", "pull", "", item("xpm:point:s/1", "", journal.OpAdd))
	rejected := &journal.Journal{Changes: []journal.Change{
		pull, resolvedAs(change(2, "агент", "rename", "", name), journal.StateRejected, 3, ""),
		change(3, "Аналитик", "reject", "", name),
	}}
	confirmed := &journal.Journal{Changes: []journal.Change{
		pull, resolvedAs(change(2, "Врач", "edit", "", note), journal.StateConfirmed, 3, ""),
		change(3, "Аналитик", "confirm", "", note),
	}}

	require.Equal(t, []journal.Item{pull.Items[0], name}, rejected.Undone(&rejected.Changes[2]))
	require.Equal(t, []journal.Item{pull.Items[0]}, rejected.Effective())
	require.Equal(t, journal.StateRejected, rejected.Changes[1].State, "the journal stays as it is")
	require.Equal(t, []journal.Item{pull.Items[0]}, confirmed.Undone(&confirmed.Changes[2]))
	require.Equal(t, []journal.Item{pull.Items[0], note}, confirmed.Effective())
	require.Nil(t, confirmed.Undone(&confirmed.Changes[0]), "not a decision")
	require.Nil(t, confirmed.Undone(nil))
}

// Разбор, который отменили, и его отмена карту не ведут: допущение снова неразобранное — его удаление не действует.
// Отмена правки после разбора, который действует, — обычная отмена: её элементы действуют.
func TestJournal_Effective_UndoneDecision(t *testing.T) {
	t.Parallel()
	name := item("xpm:point:s/1", "name", journal.OpChange)
	gone := item("xpm:point:s/2", "", journal.OpRemove)
	back := item("xpm:point:s/2", "", journal.OpAdd)
	note := item("xpm:point:s/1", "note", journal.OpChange)
	pull := change(1, "агент", "pull", "", item("xpm:point:s/1", "", journal.OpAdd), back)
	undone := &journal.Journal{Changes: []journal.Change{
		pull,
		change(2, "агент", "rename", journal.StateAssumed, name, gone),
		change(3, "Аналитик", "confirm", "", name, gone),
		change(4, "Аналитик", "undo", "", back),
	}}
	live := &journal.Journal{Changes: []journal.Change{
		pull,
		change(2, "Аналитик", "edit", "", name),
		resolvedAs(change(3, "Врач", "edit", "", note), journal.StateConfirmed, 4, ""),
		change(4, "Аналитик", "confirm", "", note),
		change(5, "Аналитик", "undo", "", name),
	}}

	rejected := &journal.Journal{Changes: []journal.Change{
		pull,
		change(2, "агент", "rename", journal.StateAssumed, name),
		change(3, "Аналитик", "reject", "", name),
		change(4, "Аналитик", "undo", "", name),
	}}
	alone := &journal.Journal{Changes: []journal.Change{pull, change(2, "Аналитик", "undo", "", name)}}

	require.Equal(t, []journal.Item{pull.Items[0], back, name}, undone.Effective())
	require.Equal(t, &undone.Changes[1], undone.Behind(name), "the assumption stands on the map again")
	require.Equal(t, &undone.Changes[0], undone.Behind(back), "the undo of a decision is not behind a place")
	require.Equal(t, []journal.Item{pull.Items[0], back, name}, rejected.Effective(), "an undone reject and its undo do nothing")
	require.Equal(t, []journal.Item{pull.Items[0], back, name, note, name}, live.Effective())
	require.Equal(t, []journal.Item{pull.Items[0], back, name}, alone.Effective(), "an undo without own edits before it acts")
}

// Последняя своя правка — без статуса, разбор и отмена тоже; перенос из файлов, неразобранная правка и правки других
// людей — не она. Разбор, который отменили, и его отмену не отменяют; своих правок нет — nil.
func TestJournal_LastBy(t *testing.T) {
	t.Parallel()
	name := item("xpm:point:s/1", "name", journal.OpChange)
	own := change(2, "Аналитик", "edit", "", name)
	undo := change(3, "Аналитик", "undo", "", name)
	confirm := change(3, "Аналитик", "confirm", "", name)
	later := []journal.Change{
		change(4, "Аналитик", "pull", "", name),
		change(5, "Аналитик", "edit", journal.StateCollision, name),
		change(6, "Врач", "edit", "", name),
	}
	tests := []struct {
		name    string
		changes []journal.Change
		by      string
		want    *journal.Change
	}{
		{"the last own edit", append([]journal.Change{change(1, "Аналитик", "add", ""), own}, later...), "Аналитик", &own},
		{"an undo is an edit too", append([]journal.Change{own, undo}, later...), "Аналитик", &undo},
		{"a decision is an edit too", []journal.Change{
			resolvedAs(change(1, "Врач", "edit", "", name), journal.StateConfirmed, 3, ""), own, confirm,
		}, "Аналитик", &confirm},
		{"an undone decision", []journal.Change{
			change(1, "Врач", "edit", journal.StateCollision, name), own, confirm, change(4, "Аналитик", "undo", "", name),
		}, "Аналитик", nil},
		{"a decision without a decided change", []journal.Change{own, confirm}, "Аналитик", nil},
		{"another author", append([]journal.Change{own}, later...), "Врач", &later[2]},
		{"no own edits", later[:2], "Аналитик", nil},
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
