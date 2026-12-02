package changesfile_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal/infra/changesfile"
)

const base = `context: 1
map: xpm:map:clinic
changes:
  - n: 1
    at: "2026-11-29T14:05:00+03:00"
    by: аналитик студии
    action: rename
    items:
      - ref: xpm:point:clinic/1
        field: name
        op: изменение
        before: Записаться
        after: Записаться к врачу
  - n: 2
    at: "2026-11-29T14:06:30.250+03:00"
    by: агент
    action: add-node
    items:
      - ref: xpm:point:clinic/2
        op: добавление
        after: {id: "2", type: point, lane: patient, name: Прийти}
      - ref: xpm:point:clinic/1
        op: перестановка
        before: null
        after: "2"
    state: подтверждено
    decided: {by: аналитик студии, at: "2026-11-29T15:00:00Z", n: 3}
  - n: 3
    at: "2026-11-29T15:00:00Z"
    by: аналитик студии
    action: confirm
    items:
      - ref: xpm:point:clinic/3
        op: удаление
        before: {id: "3"}
`

// Файл правок разобран как есть: время строкой байт в байт, адреса элементов по порядку, статус и разбор.
func TestParse(t *testing.T) {
	t.Parallel()

	doc, err := changesfile.New().Parse([]byte(base))

	require.NoError(t, err)
	require.Equal(t, journal.Document{MapRef: "xpm:map:clinic", Changes: []journal.Change{
		{
			N: 1, At: "2026-11-29T14:05:00+03:00", By: "аналитик студии", Action: "rename", Refs: []string{"xpm:point:clinic/1"},
			Items: []journal.Item{{
				Ref: "xpm:point:clinic/1", Field: "name", Op: "изменение",
				Before: json.RawMessage(`"Записаться"`), After: json.RawMessage(`"Записаться к врачу"`),
			}},
		},
		{
			N: 2, At: "2026-11-29T14:06:30.250+03:00", By: "агент", Action: "add-node",
			Refs: []string{"xpm:point:clinic/2", "xpm:point:clinic/1"}, Items: []journal.Item{
				{Ref: "xpm:point:clinic/2", Op: "добавление", After: json.RawMessage(`{"id":"2","type":"point","lane":"patient","name":"Прийти"}`)},
				{Ref: "xpm:point:clinic/1", Op: "перестановка", Before: json.RawMessage(`null`), After: json.RawMessage(`"2"`)},
			}, State: journal.StateConfirmed,
			Decided: &journal.Decision{N: 3, By: "аналитик студии", At: "2026-11-29T15:00:00Z"},
		},
		{
			N: 3, At: "2026-11-29T15:00:00Z", By: "аналитик студии", Action: "confirm", Refs: []string{"xpm:point:clinic/3"},
			Items: []journal.Item{{Ref: "xpm:point:clinic/3", Op: "удаление", Before: json.RawMessage(`{"id":"3"}`)}},
		},
	}}, doc)
	_, err = journal.NewJournal("p1", "clinic", doc, []byte(base))
	require.NoError(t, err)
}

// Пустой журнал — файл со списком правок без правок.
func TestParse_Empty(t *testing.T) {
	t.Parallel()

	doc, err := changesfile.New().Parse([]byte("context: 1\nmap: xpm:map:clinic\nchanges: []\n"))

	require.NoError(t, err)
	require.Equal(t, journal.Document{MapRef: "xpm:map:clinic", Changes: []journal.Change{}}, doc)
}

// Не по схеме — ErrInvalidJournal: лишний ключ на любой глубине, чужой тип, не один документ, не файл правок, нет
// обязательного, элемент не по виду правки.
func TestParse_Invalid(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		old, new string
	}{
		{"unknown top key", "changes:\n", "note: x\nchanges:\n"},
		{"another list of the context", "changes:\n", "marks: []\nchanges:\n"},
		{"unknown change key", "    action: confirm\n", "    action: confirm\n    note: x\n"},
		{"unknown item key", "        field: name\n", "        field: name\n        note: x\n"},
		{"unknown decided key", "n: 3}", "n: 3, note: x}"},
		{"wrong type", "  - n: 1\n", "  - n: [1]\n"},
		{"second document", "        before: {id: \"3\"}\n", "        before: {id: \"3\"}\n---\ncontext: 1\n"},
		{"no format number", "context: 1\n", ""},
		{"no map", "map: xpm:map:clinic\n", ""},
		{"no item ref", "      - ref: xpm:point:clinic/3\n", "      - field: name\n"},
		{"field not by the pattern", "        field: name\n", "        field: Name\n"},
		{"unknown op", "        op: удаление\n", "        op: замена\n"},
		{"add with before", "        op: добавление\n", "        op: добавление\n        before: x\n"},
		{"add without after", "        after: {id: \"2\", type: point, lane: patient, name: Прийти}\n", ""},
		{"delete with after", "        before: {id: \"3\"}\n", "        before: {id: \"3\"}\n        after: x\n"},
		{"delete without before", "        before: {id: \"3\"}\n", ""},
		{"change without before", "        before: Записаться\n", ""},
		{"change without after", "        after: Записаться к врачу\n", ""},
		{"move without after", "        after: \"2\"\n", ""},
		{"move to an object", "        after: \"2\"\n", "        after: {id: \"2\"}\n"},
		{"move after a number", "        before: null\n", "        before: 5\n"},
		{"move after an empty id", "        after: \"2\"\n", "        after: \"\"\n"},
		{
			"move after an alias of an empty id", "        op: перестановка\n        before: null\n        after: \"2\"\n",
			"        field: &e \"\"\n        op: перестановка\n        before: null\n        after: *e\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Contains(t, base, tc.old)
			_, err := changesfile.New().Parse([]byte(strings.Replace(base, tc.old, tc.new, 1)))
			require.ErrorIs(t, err, journal.ErrInvalidJournal)
		})
	}
	for _, data := range []string{"", "context: 1\nmap: xpm:map:clinic\n", "context: 1\nmap: xpm:map:clinic\nchanges: null\n"} {
		_, err := changesfile.New().Parse([]byte(data))
		require.ErrorIs(t, err, journal.ErrInvalidJournal, "file %q", data)
	}
}

// Сосед перестановки по псевдониму — значение якоря: id элемента, который добавила та же правка.
func TestParse_AliasNeighbour(t *testing.T) {
	t.Parallel()
	anchor, alias := `{id: "2", type`, "        after: \"2\"\n"
	require.Contains(t, base, anchor)
	require.Contains(t, base, alias)
	data := strings.Replace(base, anchor, `{id: &added "2", type`, 1)
	data = strings.Replace(data, alias, "        after: *added\n", 1)

	doc, err := changesfile.New().Parse([]byte(data))

	require.NoError(t, err)
	require.JSONEq(t, `"2"`, string(doc.Changes[1].Items[1].After))
}

// Другой номер формата — не ошибка разбора, а формат, которого приложение не знает.
func TestParse_FormatVersion(t *testing.T) {
	t.Parallel()

	_, err := changesfile.New().Parse([]byte(strings.Replace(base, "context: 1", "context: 2", 1)))

	require.ErrorIs(t, err, journal.ErrFormatVersionMismatch)
	require.NotErrorIs(t, err, journal.ErrInvalidJournal)
}
