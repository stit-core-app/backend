package module

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
)

// Лист правок — правки journal.Trusted по отбору: элементы, разбор с тем, какой правка была до него, номера разобранных и
// счётчики как есть; неразобранных — допущения и столкновения.
func TestJournalsAdapter_List(t *testing.T) {
	t.Parallel()
	a, repo, _ := newJournalsPorts(t)
	item := journal.Item{Ref: "xpm:point:clinic/2", Field: "name", Op: journal.OpChange, Before: json.RawMessage(`"Прийти"`), After: json.RawMessage(`"Прийти к врачу"`)}
	at := "2026-12-02T10:00:00+03:00"
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&journal.Journal{Slug: "clinic", Changes: []journal.Change{
		{
			N: 1, At: at, By: "агент", Action: "edit", Refs: []string{item.Ref}, Items: []journal.Item{item}, State: journal.StateConfirmed,
			Decided: &journal.Decision{N: 2, By: "Аналитик", At: at},
		},
		{N: 2, At: at, By: "Аналитик", Action: "confirm", Refs: []string{item.Ref}, Items: []journal.Item{item}},
		{N: 3, At: at, By: "агент", Action: "edit", Refs: []string{item.Ref}, Items: []journal.Item{item}, State: journal.StateAssumed},
		{N: 4, At: at, By: "Аналитик", Action: "edit", Refs: []string{item.Ref}, Items: []journal.Item{item}, State: journal.StateCollision},
		{
			N: 5, At: at, By: "Аналитик", Action: "edit", Refs: []string{item.Ref}, Items: []journal.Item{item}, State: journal.StateRejected,
			Decided: &journal.Decision{N: 6, By: "Аналитик", At: at},
		},
		{N: 6, At: at, By: "Аналитик", Action: "reject", Refs: []string{item.Ref}, Items: []journal.Item{item}},
	}}, nil).Once()

	got, err := a.List(context.Background(), "p1", "clinic", exchange.ChangeFilter{
		States: []string{journal.StateConfirmed}, Ref: item.Ref, Desc: true,
	}, paging.Page{Number: 1, Size: 5})

	require.NoError(t, err)
	items := []exchange.ChangeItem{{Ref: item.Ref, Field: "name", Op: journal.OpChange, Before: item.Before, After: item.After}}
	require.Equal(t, &exchange.MapChanges{
		Version: 6, Counts: exchange.ChangeCounts{Pending: 2, Assumed: 1, Collisions: 1, Confirmed: 1, Rejected: 1, Matched: 1},
		Changes: []exchange.ListedChange{{
			N: 1, At: at, By: "агент", Action: "edit", State: journal.StateConfirmed, Items: items,
			Decided: &exchange.ChangeDecision{N: 2, By: "Аналитик", At: at, From: journal.StateAssumed}, Decides: []int{},
		}},
	}, got)
}

// Разбор правки человека — из столкновения; у правки разбора — номера разобранных ею; страница доходит до журнала.
func TestJournalsAdapter_List_Decisions(t *testing.T) {
	t.Parallel()
	a, repo, _ := newJournalsPorts(t)
	at := "2026-12-02T10:00:00+03:00"
	item := journal.Item{Ref: "xpm:point:clinic/2", Op: journal.OpRemove, Before: json.RawMessage(`{"id":"2"}`)}
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&journal.Journal{Slug: "clinic", Changes: []journal.Change{
		{
			N: 1, At: at, By: "Аналитик", Action: "remove", Refs: []string{item.Ref}, Items: []journal.Item{item}, State: journal.StateRejected,
			Decided: &journal.Decision{N: 2, By: "Аналитик", At: at},
		},
		{N: 2, At: at, By: "Аналитик", Action: "reject", Refs: []string{item.Ref}, Items: []journal.Item{item}},
	}}, nil).Twice()

	got, err := a.List(context.Background(), "p1", "clinic", exchange.ChangeFilter{}, paging.Page{})
	second, secondErr := a.List(context.Background(), "p1", "clinic", exchange.ChangeFilter{}, paging.Page{Number: 2, Size: 1})

	require.NoError(t, err)
	require.Equal(t, &exchange.ChangeDecision{N: 2, By: "Аналитик", At: at, From: journal.StateCollision}, got.Changes[0].Decided)
	require.Nil(t, got.Changes[1].Decided)
	require.Equal(t, []int{1}, got.Changes[1].Decides)
	require.Empty(t, got.Changes[1].State)
	require.NoError(t, secondErr)
	require.Equal(t, []any{1, 2, 2}, []any{len(second.Changes), second.Changes[0].N, second.Counts.Matched}, "the second page of one")
}

// Нет журнала — нет карты в базе; файл правок не разобрать — свои sentinel exchange; сбой — как есть.
func TestJournalsAdapter_List_Refused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	legacy := &journal.Journal{Slug: "clinic", Source: []byte("context: 1\n"), Changes: []journal.Change{
		{N: 1, At: "2026-12-01T10:00:00Z", By: "агент", Action: "pull", Refs: []string{"xpm:point:clinic/2"}},
	}}
	tests := []struct {
		name    string
		arrange func(t *testing.T) *journalsAdapter
		want    error
	}{
		{"no journal", func(t *testing.T) *journalsAdapter {
			a, repo, _ := newJournalsPorts(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, journal.ErrNotFound).Once()
			return a
		}, exchange.ErrMapNotFound},
		{"infrastructure", func(t *testing.T) *journalsAdapter {
			a, repo, _ := newJournalsPorts(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
			return a
		}, failure},
		{"invalid file", func(t *testing.T) *journalsAdapter {
			a, repo, codec := newJournalsPorts(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(legacy, nil).Once()
			codec.EXPECT().Parse(mock.Anything).Return(journal.Document{}, journal.ErrInvalidJournal).Once()
			return a
		}, exchange.ErrInvalidMapFiles},
		{"format", func(t *testing.T) *journalsAdapter {
			a, repo, codec := newJournalsPorts(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(legacy, nil).Once()
			codec.EXPECT().Parse(mock.Anything).Return(journal.Document{}, journal.ErrFormatVersionMismatch).Once()
			return a
		}, exchange.ErrFormatVersionMismatch},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := tc.arrange(t).List(context.Background(), "p1", "clinic", exchange.ChangeFilter{}, paging.Page{})
			require.ErrorIs(t, err, tc.want)
		})
	}
}
