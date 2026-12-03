package journal_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
)

// change — правка n с подписью by, действием и статусом; адреса — по элементам.
func change(n int, by, action, state string, items ...journal.Item) journal.Change {
	refs := []string{}
	for _, it := range items {
		refs = append(refs, it.Ref)
	}
	return journal.Change{N: n, At: "2026-12-02T12:00:00Z", By: by, Action: action, State: state, Refs: refs, Items: items}
}

// resolvedAs — правка c, разобранная правкой n; from — какой она была до разбора, пусто — файл правок этого не пишет.
func resolvedAs(c journal.Change, state string, n int, from string) journal.Change {
	c.State, c.Decided = state, &journal.Decision{N: n, By: "Аналитик", At: "2026-12-02T13:00:00Z", From: from}
	return c
}

// Пересечение — то же место карты после версии автора: адрес тот же, поле то же или у одной из правок его нет. В счёт —
// правки, менявшие карту: человека, отмена, правки агента — и неразобранные, и отклонённые (изменить и вернуть — тоже
// изменить), confirm; не в счёт — перенос из файлов, столкновение и reject столкновения. Признак столкновения у
// разобранной правки — decided.from, а без него — подпись: правка человека получает статус только столкновением.
func TestJournal_Collides(t *testing.T) {
	t.Parallel()
	name := item("xpm:point:s/1", "name", journal.OpChange)
	whole := item("xpm:point:s/1", "", journal.OpRemove)
	note := item("xpm:point:s/1", "note", journal.OpChange)
	other := item("xpm:point:s/2", "name", journal.OpChange)
	base := change(1, "Врач", "edit", "", name)
	tests := []struct {
		name     string
		later    journal.Change
		items    []journal.Item
		expected int
		want     bool
	}{
		{"the same field later", change(2, "Врач", "edit", "", name), []journal.Item{name}, 1, true},
		{"the whole element later", change(2, "Врач", "remove", "", whole), []journal.Item{name}, 1, true},
		{"the whole element in the edit", change(2, "Врач", "edit", "", note), []journal.Item{whole}, 1, true},
		{"another field", change(2, "Врач", "edit", "", note), []journal.Item{name}, 1, false},
		{"another element", change(2, "Врач", "edit", "", other), []journal.Item{name}, 1, false},
		{"the author saw it", change(2, "Врач", "edit", "", name), []journal.Item{name}, 2, false},
		{"a version beyond the journal", change(2, "Врач", "edit", "", name), []journal.Item{name}, 9, false},
		{"a version before the journal", change(2, "Врач", "edit", "", note), []journal.Item{name}, -1, true},
		{"a pull of the same load", change(2, "агент", "pull", "", name), []journal.Item{name}, 1, false},
		{"a collision", change(2, "Врач", "edit", journal.StateCollision, name), []journal.Item{name}, 1, false},
		{"a pending change of the agent", change(2, "агент", "rename", journal.StateAssumed, name), []journal.Item{name}, 1, true},
		{"a rejected change of the agent", resolvedAs(change(2, "агент", "rename", "", name), journal.StateRejected, 3, ""), []journal.Item{name}, 1, true},
		{"an undo", change(2, "Врач", "undo", "", name), []journal.Item{name}, 1, true},
		{"a decided collision", resolvedAs(change(2, "Врач", "edit", "", name), journal.StateConfirmed, 3, ""), []journal.Item{name}, 1, false},
		{"a collision by its field", resolvedAs(change(2, "агент", "rename", "", name), journal.StateConfirmed, 3, journal.StateCollision), []journal.Item{name}, 1, false},
		{"an assumption by its field", resolvedAs(change(2, "Врач", "edit", "", name), journal.StateConfirmed, 3, journal.StateAssumed), []journal.Item{name}, 1, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			j := &journal.Journal{Changes: []journal.Change{base, tc.later}}

			require.Equal(t, tc.want, j.Collides(tc.items, tc.expected))
		})
	}
}

// reject столкновения — след отклонённого: карту он не менял, пересечения не даёт; reject правки агента вернул место —
// даёт. confirm столкновения поставил пришедшее — даёт; confirm допущения — след: допущение уже стояло на карте.
func TestJournal_Collides_Reject(t *testing.T) {
	t.Parallel()
	name := item("xpm:point:s/1", "name", journal.OpChange)
	collision := resolvedAs(change(1, "Врач", "edit", "", name), journal.StateRejected, 2, "")
	agent := resolvedAs(change(1, "агент", "rename", "", name), journal.StateRejected, 2, "")

	require.False(t, (&journal.Journal{Changes: []journal.Change{collision, change(2, "Аналитик", "reject", "", name)}}).Collides([]journal.Item{name}, 1))
	require.True(t, (&journal.Journal{Changes: []journal.Change{agent, change(2, "Аналитик", "reject", "", name)}}).Collides([]journal.Item{name}, 1))
	confirmed := resolvedAs(change(1, "Врач", "edit", "", name), journal.StateConfirmed, 2, "")
	require.True(t, (&journal.Journal{Changes: []journal.Change{confirmed, change(2, "Аналитик", "confirm", "", name)}}).Collides([]journal.Item{name}, 1),
		"a confirm of a collision changed the map")
	assumed := resolvedAs(change(1, "агент", "rename", "", name), journal.StateConfirmed, 2, "")
	require.False(t, (&journal.Journal{Changes: []journal.Change{assumed, change(2, "Аналитик", "confirm", "", name)}}).Collides([]journal.Item{name}, 1),
		"a confirm of an assumption is a trace")
	collided := resolvedAs(change(2, "Врач", "edit", "", name), journal.StateConfirmed, 4, "")
	both := &journal.Journal{Changes: []journal.Change{
		resolvedAs(change(1, "агент", "rename", "", name), journal.StateConfirmed, 3, ""), collided,
		change(3, "Аналитик", "confirm", "", name), change(4, "Аналитик", "confirm", "", name),
	}}
	require.True(t, both.Collides([]journal.Item{name}, 3), "a confirm traces its own assumption only")
}

// Правка, чьё место после версии автора меняли, ложится столкновением: номер — следующий, место занято до разбора.
// Перенос из файлов столкновением не ложится. Без пересечения правка ложится как обычно: элемент неразобранной правки —
// ErrLocked.
func TestJournal_Record_Collision(t *testing.T) {
	t.Parallel()
	name := item("xpm:point:s/1", "name", journal.OpChange)
	draft := journal.Draft{At: "2026-12-02T12:30:00Z", By: "Аналитик", Action: "edit", Items: []journal.Item{name}}
	j := &journal.Journal{Changes: []journal.Change{change(1, "Врач", "edit", "", name)}}

	got, err := j.Record(draft, 0)

	require.NoError(t, err)
	require.Equal(t, journal.Change{
		N: 2, At: draft.At, By: "Аналитик", Action: "edit", State: journal.StateCollision, Refs: []string{name.Ref}, Items: draft.Items,
	}, got)
	require.Equal(t, []string{name.Ref}, j.Locked())

	pull := journal.Draft{At: "2026-12-02T12:30:00Z", By: "агент", Action: "pull", Items: []journal.Item{item("xpm:point:s/2", "", journal.OpAdd)}}
	got, err = j.Record(pull, 0)
	require.NoError(t, err)
	require.Empty(t, got.State, "a pull of the same load is no collision")

	_, err = j.Record(draft, 3)
	require.ErrorIs(t, err, journal.ErrLocked, "a fresh edit of the element of a collision")
	require.Equal(t, 3, j.Version())

	fresh := &journal.Journal{Changes: []journal.Change{change(1, "Врач", "edit", "", name)}}
	got, err = fresh.Record(journal.Draft{At: "2026-12-02T12:30:00Z", By: "агент", Action: "pull", Items: []journal.Item{name}}, 0)
	require.NoError(t, err)
	require.Empty(t, got.State, "a pull over a later change of its place is no collision")
}

// Правка агента столкновением не ложится: без decided.from её разобранное столкновение не отличить от разобранного
// допущения. Тест упадёт, если правка агента получит статус столкновения без явного поля.
func TestJournal_Record_AgentNeverCollides(t *testing.T) {
	t.Parallel()
	name := item("xpm:point:s/1", "name", journal.OpChange)
	j := &journal.Journal{Changes: []journal.Change{change(1, "Врач", "edit", "", name)}}

	got, err := j.Record(journal.Draft{At: "2026-12-02T12:30:00Z", By: "агент", Action: "rename", Items: []journal.Item{name}}, 0)

	require.ErrorIs(t, err, journal.ErrInvalidChange)
	require.Empty(t, got.State)
	require.Equal(t, 1, j.Version(), "the journal stays")
}

// Столкновение разбирает человек правкой confirm или reject в конце журнала: у столкновения — статус и разбор. Нет
// правки — ErrChangeNotFound; разобрана — ErrAlreadyDecided; не столкновение — ErrNotPending; разбор агента, не
// confirm и не reject или не по схеме — ErrInvalidChange. Отказ журнал не меняет.
func TestJournal_Decide(t *testing.T) {
	t.Parallel()
	name := item("xpm:point:s/1", "name", journal.OpChange)
	journalOf := func() *journal.Journal {
		return &journal.Journal{Changes: []journal.Change{
			change(1, "Врач", "edit", "", name),
			change(2, "Аналитик", "edit", journal.StateCollision, name),
			change(3, "агент", "rename", journal.StateAssumed, item("xpm:point:s/2", "name", journal.OpChange)),
			resolvedAs(change(4, "Аналитик", "edit", "", name), journal.StateRejected, 5, ""),
			change(5, "Аналитик", "reject", "", name),
		}}
	}
	for _, action := range []string{"confirm", "reject"} {
		j := journalOf()

		got, err := j.Decide(2, journal.Draft{At: "2026-12-02T13:00:00Z", By: "Аналитик", Action: action, Items: []journal.Item{name}})

		require.NoError(t, err, action)
		require.Equal(t, change(6, "Аналитик", action, "", name).Items, got.Items, action)
		require.Equal(t, []any{6, "2026-12-02T13:00:00Z", action}, []any{got.N, got.At, got.Action})
		state := map[string]string{"confirm": journal.StateConfirmed, "reject": journal.StateRejected}[action]
		require.Equal(t, resolvedAs(change(2, "Аналитик", "edit", "", name), state, 6, ""), j.Changes[1])
		require.Equal(t, 6, j.Version())
	}
	for _, action := range []string{"confirm", "reject"} {
		j := journalOf()
		assumed := item("xpm:point:s/2", "name", journal.OpChange)

		got, err := j.Decide(3, journal.Draft{At: "2026-12-02T13:00:00Z", By: "Аналитик", Action: action, Items: []journal.Item{assumed}})

		require.NoError(t, err, action)
		require.Equal(t, []any{6, action}, []any{got.N, got.Action})
		state := map[string]string{"confirm": journal.StateConfirmed, "reject": journal.StateRejected}[action]
		require.Equal(t, resolvedAs(change(3, "агент", "rename", "", assumed), state, 6, ""), j.Changes[2], "an assumption is decided")
	}
	tests := []struct {
		name  string
		n     int
		draft func(d *journal.Draft)
		want  error
	}{
		{"no change before", 0, func(*journal.Draft) {}, journal.ErrChangeNotFound},
		{"no change after", 6, func(*journal.Draft) {}, journal.ErrChangeNotFound},
		{"an edit of a person", 1, func(*journal.Draft) {}, journal.ErrNotPending},
		{"decided", 4, func(*journal.Draft) {}, journal.ErrAlreadyDecided},
		{"by the agent", 2, func(d *journal.Draft) { d.By = "агент" }, journal.ErrInvalidChange},
		{"not a decision", 2, func(d *journal.Draft) { d.Action = "edit" }, journal.ErrInvalidChange},
		{"not by the schema", 2, func(d *journal.Draft) { d.At = "2026-12-02 13:00" }, journal.ErrInvalidChange},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			j := journalOf()
			d := journal.Draft{At: "2026-12-02T13:00:00Z", By: "Аналитик", Action: "reject", Items: []journal.Item{name}}
			tc.draft(&d)

			_, err := j.Decide(tc.n, d)

			require.ErrorIs(t, err, tc.want)
			require.Equal(t, journalOf(), j, "a refused decision leaves the journal")
		})
	}
}

// Карта на версии at: правка агента, разобранная после at, на ней ещё ждала разбора — её удаление элемента не
// действует, отклонённая — действует, как неразобранная; разобранная до at — по разбору. Столкновение, reject и confirm
// допущения — след: после него допущение действует само — не действуют на любой версии; версия вне журнала — его край.
func TestJournal_EffectiveAt(t *testing.T) {
	t.Parallel()
	edit := item("xpm:point:s/1", "name", journal.OpChange)
	gone := item("xpm:point:s/2", "", journal.OpRemove)
	note := item("xpm:point:s/3", "note", journal.OpChange)
	j := &journal.Journal{Changes: []journal.Change{
		change(1, "Аналитик", "edit", "", edit),
		resolvedAs(change(2, "агент", "remove-node", "", gone, note), journal.StateConfirmed, 5, ""),
		change(3, "Аналитик", "edit", journal.StateCollision, edit),
		resolvedAs(change(4, "агент", "rename", "", note), journal.StateRejected, 6, ""),
		change(5, "Аналитик", "confirm", "", gone),
		change(6, "Аналитик", "reject", "", note),
	}}

	require.Equal(t, []journal.Item{edit, note, note}, j.EffectiveAt(4), "both changes of the agent wait for a decision")
	require.Equal(t, []journal.Item{edit, gone, note}, j.EffectiveAt(6))
	require.Equal(t, j.EffectiveAt(6), j.Effective())
	require.Equal(t, j.EffectiveAt(6), j.EffectiveAt(9))
	require.Empty(t, j.EffectiveAt(-1))
}

// Действующая правка места — последняя из правок, с которых собирается карта сейчас, что его меняла, перенос тоже:
// столкновение, reject, отклонённая правка агента и удаление элемента неразобранной правкой агента место не ставили.
// Не меняла ни одна — nil.
func TestJournal_Behind(t *testing.T) {
	t.Parallel()
	name := item("xpm:point:s/1", "name", journal.OpChange)
	whole := item("xpm:point:s/1", "", journal.OpRemove)
	pull := change(1, "агент", "pull", "", item("xpm:point:s/1", "", journal.OpAdd))
	edit := change(2, "Врач", "edit", "", name)
	j := &journal.Journal{Changes: []journal.Change{
		pull,
		edit,
		resolvedAs(change(3, "агент", "rename", "", name), journal.StateRejected, 4, ""),
		change(4, "Аналитик", "reject", "", name),
		resolvedAs(change(5, "Аналитик", "edit", "", name), journal.StateRejected, 6, ""),
		change(6, "Аналитик", "reject", "", name),
		change(7, "Аналитик", "edit", journal.StateCollision, name),
		change(8, "агент", "remove-node", journal.StateAssumed, whole),
	}}

	require.Equal(t, &edit, j.Behind(name))
	require.Equal(t, &edit, j.Behind(whole), "the element is the place of its fields")
	require.Nil(t, j.Behind(item("xpm:point:s/9", "name", journal.OpChange)))
	require.Equal(t, &pull, (&journal.Journal{Changes: []journal.Change{pull}}).Behind(name), "the pull put the element")
	assumed := change(2, "агент", "rename", journal.StateAssumed, name)
	require.Equal(t, &assumed, (&journal.Journal{Changes: []journal.Change{pull, assumed}}).Behind(name),
		"a pending change of the agent stands on the map")
	require.JSONEq(t, `"после"`, string(j.Behind(name).Items[0].After))
	confirmed := resolvedAs(change(2, "агент", "rename", "", name), journal.StateConfirmed, 3, "")
	require.Equal(t, &confirmed, (&journal.Journal{Changes: []journal.Change{pull, confirmed, change(3, "Аналитик", "confirm", "", name)}}).Behind(name),
		"a confirm of an assumption is a trace: the assumption puts the place")
}
