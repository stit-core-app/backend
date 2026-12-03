package changesfile_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal/infra/changesfile"
)

// collided — правка человека, которая легла столкновением, четвёртой после base.
const collided = `  - n: 4
    at: "2026-11-29T16:00:00Z"
    by: Врач
    action: rename
    items:
      - ref: xpm:point:clinic/1
        field: name
        op: изменение
        before: Записаться
        after: Записаться онлайн
    state: столкновение
`

// rejected — столкновение 4 после разбора правкой 5 и сама правка разбора.
func rejected(t *testing.T) (journal.Document, journal.Change, journal.Change) {
	t.Helper()
	old, err := changesfile.New().Parse([]byte(base + collided))
	require.NoError(t, err)
	decided := old.Changes[3]
	decided.State, decided.Decided = journal.StateRejected, &journal.Decision{N: 5, By: "Аналитик", At: "2026-11-29T16:05:00Z"}
	reject := journal.Change{
		N: 5, At: "2026-11-29T16:05:00Z", By: "Аналитик", Action: journal.ActionReject, Refs: decided.Refs, Items: decided.Items,
	}
	return old, decided, reject
}

// Разбор переписывает файл в виде писателя: у столкновения — статус и разбор, правки разбора — в конце, прежние правки
// читаются как были.
func TestDecide(t *testing.T) {
	t.Parallel()
	codec := changesfile.New()
	old, decided, reject := rejected(t)

	got, err := codec.Decide([]byte(base+collided), "xpm:map:clinic", decided, []journal.Change{reject})

	require.NoError(t, err)
	doc, err := codec.Parse(got)
	require.NoError(t, err)
	require.Equal(t, append(append(old.Changes[:3:3], decided), reject), doc.Changes)
	require.Contains(t, string(got), "    state: отклонено\n    decided:\n      by: Аналитик\n      at: \"2026-11-29T16:05:00Z\"\n      n: 5\n"+
		"  - n: 5\n", "the decision is in the collision, the change of the decision is after it")
}

// Ключи правки не по порядку писателя после разбора — по его порядку: статус и разбор — за элементами.
func TestDecide_WriterOrder(t *testing.T) {
	t.Parallel()
	_, decided, reject := rejected(t)
	shuffled := strings.Replace(collided, "    state: столкновение\n", "", 1)
	shuffled = strings.Replace(shuffled, "    items:\n", "    state: столкновение\n    items:\n", 1)

	got, err := changesfile.New().Decide([]byte(base+shuffled), "xpm:map:clinic", decided, []journal.Change{reject})

	require.NoError(t, err)
	require.Contains(t, string(got), "        after: Записаться онлайн\n    state: отклонено\n    decided:\n", "the keys follow the writer")
}

// Список правок в строку переписывается блоком: правка разбора ложится его пунктом.
func TestDecide_FlowList(t *testing.T) {
	t.Parallel()
	codec := changesfile.New()
	src := "context: 1\nmap: xpm:map:clinic\nchanges: [{n: 1, at: \"2026-11-29T16:00:00Z\", by: Врач, action: rename, " +
		"items: [{ref: \"xpm:point:clinic/1\", field: name, op: изменение, before: а, after: б}], state: столкновение}]\n"
	old, err := codec.Parse([]byte(src))
	require.NoError(t, err)
	decided := old.Changes[0]
	decided.State, decided.Decided = journal.StateConfirmed, &journal.Decision{N: 2, By: "Аналитик", At: "2026-11-29T16:05:00Z"}
	confirm := journal.Change{
		N: 2, At: "2026-11-29T16:05:00Z", By: "Аналитик", Action: journal.ActionConfirm, Refs: decided.Refs, Items: decided.Items,
	}

	got, err := codec.Decide([]byte(src), "xpm:map:clinic", decided, []journal.Change{confirm})

	require.NoError(t, err)
	require.Contains(t, string(got), "changes:\n  - ", "the list is a block")
	doc, err := codec.Parse(got)
	require.NoError(t, err)
	require.Equal(t, []journal.Change{decided, confirm}, doc.Changes)
}

// Отмена разбора возвращает правке прежний статус и убирает её разбор: ключа decided в файле нет, где бы он ни стоял,
// отмена — в конце.
func TestDecide_Reopen(t *testing.T) {
	t.Parallel()
	codec := changesfile.New()
	old, err := codec.Parse([]byte(base))
	require.NoError(t, err)
	reopened := old.Changes[1]
	reopened.State, reopened.Decided = journal.StateAssumed, nil
	undo := journal.Change{
		N: 4, At: "2026-11-29T16:05:00Z", By: "аналитик студии", Action: journal.ActionUndo, Refs: old.Changes[2].Refs,
		Items: old.Changes[2].Items,
	}

	decided := "    decided: {by: аналитик студии, at: \"2026-11-29T15:00:00Z\", n: 3}\n"
	early := strings.Replace(strings.Replace(base, decided, "", 1), "    by: агент\n", "    by: агент\n"+decided, 1)

	for _, src := range []string{base, early} {
		got, err := codec.Decide([]byte(src), "xpm:map:clinic", reopened, []journal.Change{undo})

		require.NoError(t, err)
		doc, err := codec.Parse(got)
		require.NoError(t, err)
		require.Equal(t, []journal.Change{old.Changes[0], reopened, old.Changes[2], undo}, doc.Changes, "no decided key is left")
	}
}

// Разобрать в файле нечего — ErrInvalidJournal: файл не YAML или не по схеме, чужая карта, номера нет в файле, список
// правок или правка — псевдоним, правку разбора писатель не пишет.
func TestDecide_Invalid(t *testing.T) {
	t.Parallel()
	_, decided, reject := rejected(t)
	zero, beyond, second := decided, decided, decided
	zero.N, beyond.N, second.N = 0, 5, 2
	aliased := "context: 1\nmap: xpm:map:clinic\nchanges:\n  - n: 1\n    at: \"2026-11-29T14:05:00+03:00\"\n    by: Врач\n" +
		"    action: rename\n    items:\n      - ref: xpm:point:clinic/1\n        op: добавление\n" +
		"        after: &two {n: 2, at: \"2026-11-29T16:00:00Z\", by: Врач, action: rename, items: [], state: столкновение}\n" +
		"  - *two\n"
	merged := "context: 1\nmap: xpm:map:clinic\n<<: {changes: [{n: 1, at: \"2026-11-29T16:00:00Z\", by: Врач, action: rename, " +
		"items: [], state: столкновение}]}\n"
	listed := "context: 1\nmap: xpm:map:clinic\n<<: {changes: &list [{n: 1, at: \"2026-11-29T16:00:00Z\", by: Врач, " +
		"action: rename, items: [], state: столкновение}]}\nchanges: *list\n"
	first := decided
	first.N = 1
	bad := reject
	bad.Items = []journal.Item{{Ref: "xpm:point:clinic/1", Op: journal.OpAdd, After: json.RawMessage(`{`)}}
	big := reject
	big.Items = []journal.Item{{Ref: "xpm:point:clinic/1", Op: journal.OpAdd, After: json.RawMessage(`"` + strings.Repeat("я", 5<<20) + `"`)}}
	tests := []struct {
		name    string
		src     string
		mapRef  string
		decided journal.Change
		changes []journal.Change
	}{
		{"not YAML", "a: [\n", "xpm:map:clinic", decided, nil},
		{"not a changes file", "context: 1\nmap: xpm:map:clinic\n", "xpm:map:clinic", decided, nil},
		{"another map", base + collided, "xpm:map:other", decided, nil},
		{"no change zero", base + collided, "xpm:map:clinic", zero, nil},
		{"no such change", base + collided, "xpm:map:clinic", beyond, nil},
		{"a change by alias", aliased, "xpm:map:clinic", second, nil},
		{"changes by a merge key", merged, "xpm:map:clinic", first, nil},
		{"changes by alias", listed, "xpm:map:clinic", first, nil},
		{"a decision not written", base + collided, "xpm:map:clinic", decided, []journal.Change{bad}},
		{"a file the writer refuses", base + collided, "xpm:map:clinic", decided, []journal.Change{big}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := changesfile.New().Decide([]byte(tc.src), tc.mapRef, tc.decided, tc.changes)

			require.ErrorIs(t, err, journal.ErrInvalidJournal)
			require.Nil(t, got)
		})
	}
}

// Разбор из файла — с тем, какой правка была до него, если файл это пишет.
func TestParse_DecidedFrom(t *testing.T) {
	t.Parallel()
	src := strings.Replace(base, "decided: {by: аналитик студии, at: \"2026-11-29T15:00:00Z\", n: 3}",
		"decided: {by: аналитик студии, at: \"2026-11-29T15:00:00Z\", n: 3, from: допущение}", 1)

	doc, err := changesfile.New().Parse([]byte(src))

	require.NoError(t, err)
	require.Equal(t, &journal.Decision{N: 3, By: "аналитик студии", At: "2026-11-29T15:00:00Z", From: journal.StateAssumed}, doc.Changes[1].Decided)
}
