package module

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	journalmocks "git.stit.tech/stit-core-app/backend/internal/domain/journal/mocks"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
)

// newJournals — адаптер над journal.Trusted на строгом моке репозитория журналов.
func newJournals(t *testing.T) (journalsAdapter, *journalmocks.MockJournalRepository) {
	t.Helper()
	repo := journalmocks.NewMockJournalRepository(t)
	return journalsAdapter{journals: journal.NewTrusted(journal.TrustedDeps{Journals: repo})}, repo
}

// Журналы карт — время последней правки и число неразобранных по адресу карты; версия и автор сводке не нужны.
func TestJournalsAdapter_Heads(t *testing.T) {
	t.Parallel()
	a, repo := newJournals(t)
	repo.EXPECT().Heads(mock.Anything, "p1", []string{"a", "b"}, []string{journal.StateAssumed, journal.StateCollision}).
		Return(map[string]journal.Head{"a": {Version: 3, At: "2026-12-02T10:00:00+03:00", By: "агент", Pending: 2}}, nil).Once()

	got, err := a.Heads(context.Background(), "p1", []string{"a", "b"})

	require.NoError(t, err)
	require.Equal(t, map[string]project.JournalHead{"a": {At: "2026-12-02T10:00:00+03:00", Pending: 2}}, got)
}

// ID проекта не по форме — журналов нет, а не отказ перечня; сбой базы — как есть.
func TestJournalsAdapter_HeadsErrors(t *testing.T) {
	t.Parallel()
	a, repo := newJournals(t)
	repo.EXPECT().Heads(mock.Anything, "bad", mock.Anything, mock.Anything).Return(nil, journal.ErrNotFound).Once()
	got, err := a.Heads(context.Background(), "bad", []string{})
	require.NoError(t, err)
	require.Empty(t, got)
	require.NotNil(t, got)

	failure := errors.New("db down")
	repo.EXPECT().Heads(mock.Anything, "p1", mock.Anything, mock.Anything).Return(nil, failure).Once()
	got, err = a.Heads(context.Background(), "p1", []string{})
	require.ErrorIs(t, err, failure)
	require.Nil(t, got)
}
