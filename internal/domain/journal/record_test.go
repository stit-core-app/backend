package journal_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
)

func rename(before, after string) journal.Item {
	return journal.Item{
		Ref: "xpm:point:clinic/2", Field: "name", Op: journal.OpChange,
		Before: json.RawMessage(`"` + before + `"`), After: json.RawMessage(`"` + after + `"`),
	}
}

// Правка ложится следующим номером без статуса, адреса — по элементам; журнал правки не меняет её элементов.
func TestJournal_Record(t *testing.T) {
	t.Parallel()
	j, err := journal.NewJournal("p1", "clinic", sample(), nil)
	require.NoError(t, err)
	items := []journal.Item{rename("Прийти", "Прийти к врачу"), {
		Ref: "xpm:lane:clinic/doctor", Op: journal.OpMove, Before: json.RawMessage(`null`), After: json.RawMessage(`"admin"`),
	}}

	got, err := j.Record(journal.Draft{At: "2026-12-02T12:00:00Z", By: "Аналитик", Action: "edit", Items: items}, 5)

	require.NoError(t, err)
	want := journal.Change{
		N: 6, At: "2026-12-02T12:00:00Z", By: "Аналитик", Action: "edit", Items: items,
		Refs: []string{"xpm:point:clinic/2", "xpm:lane:clinic/doctor"},
	}
	require.Equal(t, want, got)
	require.Equal(t, 6, j.Version())
	require.Equal(t, want, j.Changes[5])
	items[0].Ref = "xpm:point:clinic/9"
	require.Equal(t, "xpm:point:clinic/2", j.Changes[5].Items[0].Ref, "the journal keeps its own copy of the items")
}

// Правка не по схеме — ErrInvalidChange: нет элементов, адрес или поле не по образцу, значение не JSON или с символом
// NUL, значения не по виду правки, вид неизвестен, время, подпись или действие не по образцу. Элемент неразобранной
// правки — ErrLocked.
func TestJournal_Record_Refused(t *testing.T) {
	t.Parallel()
	ok := rename("Прийти", "Прийти к врачу")
	value := json.RawMessage(`"x"`)
	cases := []struct {
		name  string
		draft func(d *journal.Draft)
		err   error
	}{
		{"no items", func(d *journal.Draft) { d.Items = nil }, journal.ErrInvalidChange},
		{"ref", func(d *journal.Draft) { d.Items[0].Ref = "point 2" }, journal.ErrInvalidChange},
		{"field", func(d *journal.Draft) { d.Items[0].Field = "Name" }, journal.ErrInvalidChange},
		{"before not JSON", func(d *journal.Draft) { d.Items[0].Before = json.RawMessage(`{`) }, journal.ErrInvalidChange},
		{"after not JSON", func(d *journal.Draft) { d.Items[0].After = json.RawMessage(`{`) }, journal.ErrInvalidChange},
		{"NUL in a value after", func(d *journal.Draft) { d.Items[0].After = json.RawMessage(`"a\u0000b"`) }, journal.ErrInvalidChange},
		{"NUL in a key before", func(d *journal.Draft) {
			d.Items[0].Before = json.RawMessage(`{"name":[1,{"a\u0000":"b"}]}`)
		}, journal.ErrInvalidChange},
		{"add with before", func(d *journal.Draft) { d.Items[0].Op = journal.OpAdd }, journal.ErrInvalidChange},
		{"remove with after", func(d *journal.Draft) { d.Items[0].Op = journal.OpRemove }, journal.ErrInvalidChange},
		{"change without before", func(d *journal.Draft) { d.Items[0].Before = nil }, journal.ErrInvalidChange},
		{"move after an object", func(d *journal.Draft) {
			d.Items[0] = journal.Item{Ref: "xpm:lane:clinic/a", Op: journal.OpMove, Before: value, After: json.RawMessage(`{}`)}
		}, journal.ErrInvalidChange},
		{"move after an empty id", func(d *journal.Draft) {
			d.Items[0] = journal.Item{Ref: "xpm:lane:clinic/a", Op: journal.OpMove, Before: json.RawMessage(`""`), After: value}
		}, journal.ErrInvalidChange},
		{"unknown op", func(d *journal.Draft) { d.Items[0].Op = "замена" }, journal.ErrInvalidChange},
		{"time", func(d *journal.Draft) { d.At = "2026-12-02 12:00" }, journal.ErrInvalidChange},
		{"signature", func(d *journal.Draft) { d.By = " " }, journal.ErrInvalidChange},
		{"action", func(d *journal.Draft) { d.Action = "Edit" }, journal.ErrInvalidChange},
		{"pending element", func(d *journal.Draft) { d.Items[0].Ref = "xpm:lane:clinic/patient" }, journal.ErrLocked},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			j, err := journal.NewJournal("p1", "clinic", sample(), nil)
			require.NoError(t, err)
			d := journal.Draft{At: "2026-12-02T12:00:00Z", By: "Аналитик", Action: "edit", Items: []journal.Item{ok}}
			tc.draft(&d)

			_, err = j.Record(d, 5)

			require.ErrorIs(t, err, tc.err)
			require.Equal(t, 5, j.Version(), "a refused change is not in the journal")
		})
	}
	j, err := journal.NewJournal("p1", "clinic", sample(), nil)
	require.NoError(t, err)
	for _, it := range []journal.Item{
		{Ref: "xpm:lane:clinic/a", Op: journal.OpAdd, After: value},
		{Ref: "xpm:lane:clinic/a", Op: journal.OpAdd, After: json.RawMessage(`{"name":"\\u0000"}`)},
		{Ref: "xpm:lane:clinic/a", Op: journal.OpRemove, Before: value},
		{Ref: "xpm:lane:clinic/a", Op: journal.OpMove, Before: json.RawMessage(`"b"`), After: json.RawMessage(`null`)},
	} {
		_, err := j.Record(journal.Draft{At: "2026-12-02T12:00:00Z", By: "Аналитик", Action: "edit", Items: []journal.Item{it}}, j.Version())
		require.NoError(t, err, "op %s", it.Op)
	}
}
