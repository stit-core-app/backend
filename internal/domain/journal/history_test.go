package journal_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
)

// decided — журнал карты clinic со всеми статусами: две правки агента подтверждены одной правкой confirm, столкновение
// человека отклонено, правка человека без статуса, допущение и неразобранное столкновение.
func decided(t *testing.T) *journal.Journal {
	t.Helper()
	at := func(n int) string { return fmt.Sprintf("2026-12-0%dT10:00:00+03:00", n) }
	j, err := journal.NewJournal("p1", "clinic", journal.Document{MapRef: "xpm:map:clinic", Changes: []journal.Change{
		{
			N: 1, At: at(1), By: "агент", Action: "add", Refs: []string{"xpm:point:clinic/2"}, State: journal.StateConfirmed,
			Decided: &journal.Decision{N: 4, By: "Аналитик", At: at(4)},
		},
		{
			N: 2, At: at(2), By: "агент", Action: "edit", Refs: []string{"xpm:point:clinic/1"}, State: journal.StateConfirmed,
			Decided: &journal.Decision{N: 4, By: "Аналитик", At: at(4)},
		},
		{
			N: 3, At: at(3), By: "Аналитик", Action: "edit", Refs: []string{"xpm:point:clinic/1"}, State: journal.StateRejected,
			Decided: &journal.Decision{N: 5, By: "Аналитик", At: at(5)},
		},
		{N: 4, At: at(4), By: "Аналитик", Action: "confirm", Refs: []string{"xpm:point:clinic/2", "xpm:point:clinic/1"}},
		{N: 5, At: at(5), By: "Аналитик", Action: "reject", Refs: []string{"xpm:point:clinic/1"}},
		{N: 6, At: at(6), By: "Аналитик", Action: "edit", Refs: []string{"xpm:point:clinic/3"}},
		{N: 7, At: at(7), By: "агент", Action: "edit", Refs: []string{"xpm:point:clinic/1", "xpm:lane:clinic/patient"}, State: journal.StateAssumed},
		{N: 8, At: at(8), By: "Аналитик", Action: "edit", Refs: []string{"xpm:point:clinic/3"}, State: journal.StateCollision},
	}}, nil)
	require.NoError(t, err)
	return j
}

// numbers — номера правок листа по порядку.
func numbers(l journal.Listing) []int {
	out := []int{}
	for _, e := range l.Changes {
		out = append(out, e.N)
	}
	return out
}

// Без отбора — все правки с первых: разобранная знает, какой была до разбора (агента — допущением, человека —
// столкновением), правка разбора — номера разобранных ею; счётчики — по всему журналу.
func TestJournal_Select(t *testing.T) {
	t.Parallel()
	j := decided(t)

	l := j.Select(journal.Selection{})

	require.Equal(t, []int{1, 2, 3, 4, 5, 6, 7, 8}, numbers(l))
	require.Equal(t, 8, l.Version)
	require.Equal(t, 8, l.Matched)
	require.Equal(t, journal.Counts{Assumed: 1, Collisions: 1, Confirmed: 2, Rejected: 1}, l.Counts)
	require.Equal(t, 2, l.Counts.Pending())
	require.Equal(t, journal.Entry{Change: j.Changes[0], From: journal.StateAssumed, Decides: []int{}}, l.Changes[0])
	require.Equal(t, journal.Entry{Change: j.Changes[2], From: journal.StateCollision, Decides: []int{}}, l.Changes[2])
	require.Equal(t, journal.Entry{Change: j.Changes[3], Decides: []int{1, 2}}, l.Changes[3])
	require.Equal(t, journal.Entry{Change: j.Changes[4], Decides: []int{3}}, l.Changes[4])
	require.Equal(t, journal.Entry{Change: j.Changes[6], Decides: []int{}}, l.Changes[6])
}

// Отбор по статусам и адресу элемента — вместе; с последних — обратным порядком; matched — под отбором без учёта
// страницы, счётчики — по всему журналу.
func TestJournal_Select_Filtered(t *testing.T) {
	t.Parallel()
	pending := []string{journal.StateAssumed, journal.StateCollision}
	tests := []struct {
		name    string
		s       journal.Selection
		want    []int
		matched int
	}{
		{"pending", journal.Selection{States: pending}, []int{7, 8}, 2},
		{"element, newest first", journal.Selection{Ref: "xpm:point:clinic/1", Desc: true}, []int{7, 5, 4, 3, 2}, 5},
		{"element and state", journal.Selection{States: pending, Ref: "xpm:point:clinic/3"}, []int{8}, 1},
		{"no change of the element", journal.Selection{Ref: "xpm:point:clinic/9"}, []int{}, 0},
		{"page", journal.Selection{Page: paging.Page{Number: 2, Size: 3}}, []int{4, 5, 6}, 8},
		{"last page", journal.Selection{Page: paging.Page{Number: 3, Size: 3}}, []int{7, 8}, 8},
		{"newest page", journal.Selection{Desc: true, Page: paging.Page{Number: 2, Size: 3}}, []int{5, 4, 3}, 8},
		{"past the end", journal.Selection{Page: paging.Page{Number: 4, Size: 3}}, []int{}, 8},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			l := decided(t).Select(tc.s)
			require.Equal(t, tc.want, numbers(l))
			require.Equal(t, tc.matched, l.Matched)
			require.Equal(t, journal.Counts{Assumed: 1, Collisions: 1, Confirmed: 2, Rejected: 1}, l.Counts)
			require.NotNil(t, l.Changes)
		})
	}
}

// Пустой журнал — версия 0, счётчики нули, лист пуст, но не nil.
func TestJournal_Select_Empty(t *testing.T) {
	t.Parallel()
	j, err := journal.NewJournal("p1", "clinic", journal.Document{MapRef: "xpm:map:clinic"}, nil)
	require.NoError(t, err)

	l := j.Select(journal.Selection{States: []string{journal.StateAssumed}})

	require.Equal(t, journal.Listing{Changes: []journal.Entry{}}, l)
}
