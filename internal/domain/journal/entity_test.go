package journal_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
)

// sample — журнал карты clinic: правка человека, правка агента, разобранная правкой confirm, и неразобранные
// допущение и столкновение.
func sample() journal.Document {
	return journal.Document{MapRef: "xpm:map:clinic", Changes: []journal.Change{
		{N: 1, At: "2026-11-29T14:05:00+03:00", By: "аналитик студии", Action: "rename", Refs: []string{"xpm:point:clinic/1"}},
		{
			N: 2, At: "2026-11-29T14:06:30.250+03:00", By: "агент", Action: "add-node",
			Refs: []string{"xpm:point:clinic/2", "xpm:point:clinic/1"}, State: journal.StateConfirmed,
			Decided: &journal.Decision{N: 3, By: "аналитик студии", At: "2026-11-29T15:00:00Z"},
		},
		{N: 3, At: "2026-11-29T15:00:00Z", By: "аналитик студии", Action: "confirm", Refs: []string{"xpm:point:clinic/2"}},
		{N: 4, At: "2026-11-29T15:10:00+03:00", By: "агент", Action: "rename", Refs: []string{"xpm:point:clinic/1"}, State: journal.StateAssumed},
		{
			N: 5, At: "2026-11-29T15:11:00+03:00", By: "аналитик студии", Action: "move-below",
			Refs: []string{"xpm:point:clinic/1", "xpm:lane:clinic/patient"}, State: journal.StateCollision,
		},
	}}
}

// Журнал — правки файла как есть: время строкой байт в байт, версия — номер последней правки; файл — своя копия.
func TestNewJournal(t *testing.T) {
	t.Parallel()
	source := []byte("context: 1\n")

	j, err := journal.NewJournal("p1", "clinic", sample(), source)

	require.NoError(t, err)
	require.Equal(t, &journal.Journal{ProjectID: "p1", Slug: "clinic", Source: source, Changes: sample().Changes}, j)
	require.Equal(t, "2026-11-29T14:06:30.250+03:00", j.Changes[1].At)
	require.Equal(t, 5, j.Version())
	require.Equal(t, "xpm:map:clinic", j.Ref())
	source[0] = 'X'
	require.Equal(t, byte('c'), j.Source[0], "the journal keeps its own copy of the file")
}

// Нет файла правок — пустой журнал версии 0 без неразобранных правок.
func TestNewJournal_NoFile(t *testing.T) {
	t.Parallel()

	j, err := journal.NewJournal("p1", "clinic", journal.Document{MapRef: "xpm:map:clinic"}, nil)

	require.NoError(t, err)
	require.Equal(t, &journal.Journal{ProjectID: "p1", Slug: "clinic", Changes: []journal.Change{}}, j)
	require.Zero(t, j.Version())
	require.Empty(t, j.Pending())
	require.Empty(t, j.Locked())
}

// Не по схеме — ErrInvalidJournal: адрес другой карты, номера не по порядку с 1, значения не по образцам или с символом
// NUL (его не держат строки базы: подпись, адрес, значение), статус и разбор не друг к другу.
func TestNewJournal_Invalid(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		slug   string
		change func(d *journal.Document)
	}{
		{"slug not by the pattern", "Clinic", func(d *journal.Document) { d.MapRef = "xpm:map:Clinic" }},
		{"slug over the limit", strings.Repeat("a", 101), func(d *journal.Document) { d.MapRef = "xpm:map:" + strings.Repeat("a", 101) }},
		{"another map", "clinic", func(d *journal.Document) { d.MapRef = "xpm:map:other" }},
		{"numbers start with 2", "clinic", func(d *journal.Document) { d.Changes = d.Changes[1:] }},
		{"number repeats", "clinic", func(d *journal.Document) { d.Changes[1].N = 1 }},
		{"at without a zone", "clinic", func(d *journal.Document) { d.Changes[0].At = "2026-11-29T14:05:00" }},
		{"at not in the calendar", "clinic", func(d *journal.Document) { d.Changes[0].At = "2026-02-30T14:05:00Z" }},
		{"at with a comma fraction", "clinic", func(d *journal.Document) { d.Changes[0].At = "2026-11-29T14:05:00,5+03:00" }},
		{"blank by", "clinic", func(d *journal.Document) { d.Changes[0].By = " " }},
		{"NUL in by", "clinic", func(d *journal.Document) { d.Changes[0].By = "агент\x00" }},
		{"action not a slug", "clinic", func(d *journal.Document) { d.Changes[0].Action = "Rename" }},
		{"no items", "clinic", func(d *journal.Document) { d.Changes[0].Refs = nil }},
		{"item address", "clinic", func(d *journal.Document) { d.Changes[1].Refs[1] = "point 1" }},
		{"NUL in an item address", "clinic", func(d *journal.Document) { d.Changes[1].Refs[1] += "\x00" }},
		{"NUL in a value", "clinic", func(d *journal.Document) {
			d.Changes[0].Items = []journal.Item{{
				Ref: "xpm:point:clinic/1", Field: "name", Op: journal.OpChange, Before: json.RawMessage(`"a"`), After: json.RawMessage(`"a\u0000"`),
			}}
		}},
		{"unknown state", "clinic", func(d *journal.Document) { d.Changes[3].State = "черновик" }},
		{"decided without a decided state", "clinic", func(d *journal.Document) { d.Changes[1].State = journal.StateAssumed }},
		{"decided state without decided", "clinic", func(d *journal.Document) { d.Changes[1].Decided = nil }},
		{"decided by an earlier confirm", "clinic", func(d *journal.Document) {
			d.Changes[0].Action, d.Changes[1].Decided.N = "confirm", 1
		}},
		{"decided by the change itself", "clinic", func(d *journal.Document) {
			d.Changes[1].Action, d.Changes[1].Decided.N = "confirm", 2
		}},
		{"decided beyond the journal", "clinic", func(d *journal.Document) { d.Changes[1].Decided.N = 6 }},
		{"decided by a change that is not confirm or reject", "clinic", func(d *journal.Document) { d.Changes[1].Decided.N = 4 }},
		{"decided at", "clinic", func(d *journal.Document) { d.Changes[1].Decided.At = "вчера" }},
		{"decided by blank", "clinic", func(d *journal.Document) { d.Changes[1].Decided.By = "" }},
		{"NUL in decided by", "clinic", func(d *journal.Document) { d.Changes[1].Decided.By = "агент\x00" }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := sample()
			tc.change(&doc)
			_, err := journal.NewJournal("p1", tc.slug, doc, nil)
			require.ErrorIs(t, err, journal.ErrInvalidJournal)
		})
	}
}

// Предел имени папки — 100 байт включительно.
func TestNewJournal_SlugLimit(t *testing.T) {
	t.Parallel()
	slug := strings.Repeat("a", 100)

	j, err := journal.NewJournal("p1", slug, journal.Document{MapRef: "xpm:map:" + slug}, nil)

	require.NoError(t, err)
	require.Equal(t, slug, j.Slug)
}

// Разбор правкой reject тоже годится.
func TestNewJournal_RejectDecides(t *testing.T) {
	t.Parallel()
	doc := sample()
	doc.Changes[1].State, doc.Changes[2].Action = journal.StateRejected, "reject"

	_, err := journal.NewJournal("p1", "clinic", doc, nil)

	require.NoError(t, err)
}

// Неразобранные — допущение и столкновение; занятые элементы — их адреса без повторов по порядку журнала.
func TestJournal_PendingAndLocked(t *testing.T) {
	t.Parallel()
	j, err := journal.NewJournal("p1", "clinic", sample(), nil)
	require.NoError(t, err)

	require.Equal(t, []journal.Change{sample().Changes[3], sample().Changes[4]}, j.Pending())
	require.Equal(t, []string{"xpm:point:clinic/1", "xpm:lane:clinic/patient"}, j.Locked())
}
