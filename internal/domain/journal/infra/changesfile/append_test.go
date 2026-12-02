package changesfile_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal/infra/changesfile"
)

// added — две новые правки: изменение поля и добавление узла с перестановкой, разобранная правка.
var added = []journal.Change{
	{
		N: 4, At: "2026-12-02T12:00:00+03:00", By: "Аналитик", Action: "rename", Refs: []string{"xpm:point:clinic/1"},
		Items: []journal.Item{{
			Ref: "xpm:point:clinic/1", Field: "name", Op: "изменение",
			Before: json.RawMessage(`"Записаться к врачу"`), After: json.RawMessage(`"Записаться: онлайн"`),
		}},
	},
	{
		N: 5, At: "2026-12-02T12:01:00+03:00", By: "агент", Action: "add-node",
		Refs: []string{"xpm:point:clinic/4", "xpm:point:clinic/4"}, Items: []journal.Item{
			{Ref: "xpm:point:clinic/4", Op: "добавление", After: json.RawMessage(`{"id":"4","type":"point","lane":"patient","name":"Прийти"}`)},
			{Ref: "xpm:point:clinic/4", Op: "перестановка", Before: json.RawMessage(`null`), After: json.RawMessage(`"2"`)},
		},
		State: journal.StateConfirmed, Decided: &journal.Decision{N: 6, By: "Аналитик", At: "2026-12-02T12:05:00+03:00"},
	},
}

const addedText = `  - n: 4
    at: "2026-12-02T12:00:00+03:00"
    by: Аналитик
    action: rename
    items:
      - ref: xpm:point:clinic/1
        field: name
        op: изменение
        before: Записаться к врачу
        after: "Записаться: онлайн"
  - n: 5
    at: "2026-12-02T12:01:00+03:00"
    by: агент
    action: add-node
    items:
      - ref: xpm:point:clinic/4
        op: добавление
        after: {id: "4", type: point, lane: patient, name: Прийти}
      - ref: xpm:point:clinic/4
        op: перестановка
        before: null
        after: "2"
    state: подтверждено
    decided:
      by: Аналитик
      at: "2026-12-02T12:05:00+03:00"
      n: 6
`

// Новые правки — дозапись в конец: прежний текст байт в байт, правки — в виде писателя; нового файла — весь файл.
func TestAppend(t *testing.T) {
	t.Parallel()
	codec := changesfile.New()

	handmade := strings.Replace(base, `before: {id: "3"}`, "before: {id: '3'}  # third", 1)

	got, err := codec.Append([]byte(handmade), "xpm:map:clinic", added)
	require.NoError(t, err)
	require.Equal(t, handmade+addedText, string(got), "the old text stays byte for byte")

	got, err = codec.Append([]byte(strings.TrimSuffix(handmade, "\n")), "xpm:map:clinic", added)
	require.NoError(t, err)
	require.Equal(t, handmade+addedText, string(got), "a file without the last line break gets it")

	got, err = codec.Append(nil, "xpm:map:clinic", added)
	require.NoError(t, err)
	require.Equal(t, "context: 1\nmap: xpm:map:clinic\nchanges:\n"+addedText, string(got))
	doc, err := codec.Parse(got)
	require.NoError(t, err)
	require.Equal(t, added, doc.Changes, "the written changes read back the same")
}

// Список правок не в конце, пустой, с концом документа «...» после него или с пунктами не с «- » — файл целиком в
// виде писателя с новыми правками в конце.
func TestAppend_Rewrites(t *testing.T) {
	t.Parallel()
	whole := "context: 1\nmap: xpm:map:clinic\nchanges:\n"
	first := "  - n: 1\n    at: \"2026-11-29T14:05:00+03:00\"\n    by: агент\n    action: confirm\n    items:\n" +
		"      - ref: xpm:point:clinic/3\n        op: удаление\n        before: {id: \"3\"}\n"
	cases := []struct{ name, in, want string }{
		{"empty list", "context: 1\nmap: xpm:map:clinic\nchanges: []\n", whole + addedText},
		{"list not last", "changes:\n" + first + "map: xpm:map:clinic\ncontext: 1\n", whole + first + addedText},
		{"document end", whole + first + "...\n", whole + first + addedText},
		{"item on the next line", whole + strings.Replace(first, "  - n: 1", "  -\n    n: 1", 1), whole + first + addedText},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := changesfile.New().Append([]byte(tc.in), "xpm:map:clinic", added)

			require.NoError(t, err)
			require.Equal(t, tc.want, string(got))
		})
	}
}

// Последнее значение файла без перевода строки в конце — блок «|»: дозапись дала бы ему перевод строки, поэтому файл
// пишется целиком, и прежние правки читаются как были.
func TestAppend_BlockAtTheEnd(t *testing.T) {
	t.Parallel()
	codec := changesfile.New()
	src := "context: 1\nmap: xpm:map:clinic\nchanges:\n  - n: 1\n    at: \"2026-11-29T14:05:00+03:00\"\n    by: агент\n" +
		"    action: confirm\n    items:\n      - ref: xpm:point:clinic/3\n        op: удаление\n        before: |\n          текст"
	old, err := codec.Parse([]byte(src))
	require.NoError(t, err)
	require.JSONEq(t, `"текст"`, string(old.Changes[0].Items[0].Before))

	got, err := codec.Append([]byte(src), "xpm:map:clinic", added)

	require.NoError(t, err)
	doc, err := codec.Parse(got)
	require.NoError(t, err)
	require.Equal(t, append(old.Changes, added...), doc.Changes, "the old block value keeps its text")
}

// Файл не YAML или не по схеме и значение элемента не JSON — ErrInvalidJournal; файл больше предела писателя — тоже.
func TestAppend_Invalid(t *testing.T) {
	t.Parallel()
	codec := changesfile.New()
	for _, src := range []string{"a: [\n", "context: 1\nmap: xpm:map:clinic\n"} {
		_, err := codec.Append([]byte(src), "xpm:map:clinic", added)
		require.ErrorIs(t, err, journal.ErrInvalidJournal, src)
	}
	bad := []journal.Change{{N: 1, Items: []journal.Item{{Ref: "xpm:point:clinic/1", Op: "добавление", After: json.RawMessage(`{`)}}}}
	_, err := codec.Append(nil, "xpm:map:clinic", bad)
	require.ErrorIs(t, err, journal.ErrInvalidJournal)
	big := []journal.Change{{N: 4, At: "2026-12-02T12:00:00Z", By: "Аналитик", Action: "rename", Items: []journal.Item{{
		Ref: "xpm:point:clinic/1", Op: "добавление", After: json.RawMessage(`"` + strings.Repeat("я", 5<<20) + `"`),
	}}}}
	for _, src := range [][]byte{nil, []byte(base)} {
		_, err = codec.Append(src, "xpm:map:clinic", big)
		require.ErrorIs(t, err, journal.ErrInvalidJournal)
	}
}

// Значение элемента, которого нет в JSON, — ErrInvalidJournal разбора.
func TestParse_ItemValue(t *testing.T) {
	t.Parallel()

	_, err := changesfile.New().Parse([]byte(strings.Replace(base, "after: Записаться к врачу", "after: !foo x", 1)))

	require.ErrorIs(t, err, journal.ErrInvalidJournal)
}
