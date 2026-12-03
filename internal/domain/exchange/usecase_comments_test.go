package exchange_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

// Ветки карты — из базы по отбору как есть; ветка элемента, которого нет среди адресов карты и которого не держит
// неразобранная правка, отмечена; карта целиком и подготовка есть всегда.
func TestListMapComments(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	filter := exchange.CommentFilter{State: "открыт"}
	thread := func(n int, ref string) exchange.CommentThread {
		return exchange.CommentThread{N: n, Ref: ref, State: "открыт", Posts: []exchange.CommentPost{{By: "агент", At: "t", Text: "?"}}}
	}
	stored := &exchange.MapComments{Open: 5, Resolved: 1, Threads: []exchange.CommentThread{
		thread(1, "xpm:point:clinic/1"), thread(2, "xpm:point:clinic/9"), thread(3, "xpm:point:clinic/7"),
		thread(4, "xpm:map:clinic"), thread(5, "xpm:prep:clinic"),
	}}
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}, clinicFolder}, nil).Once()
	m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(&exchange.Journal{Locked: []string{"xpm:point:clinic/7"}}, nil).Once()
	m.mapRead.EXPECT().Refs(mock.Anything, "p1", "clinic").Return([]string{"xpm:point:clinic/1", "xpm:stage:clinic/a"}, nil).Once()
	m.threads.EXPECT().Comments(mock.Anything, "p1", "clinic", filter).Return(stored, nil).Once()

	got, err := uc.ListMapComments(identitytest.Admin("a1"), "p1", "clinic", filter)

	require.NoError(t, err)
	require.Equal(t, []int{5, 1}, []int{got.Open, got.Resolved})
	var removed []int
	for _, th := range got.Threads {
		if th.Removed {
			removed = append(removed, th.N)
		}
	}
	require.Equal(t, []int{2}, removed, "only the element that is not on the map and not under a pending change")
}

// Не админ — отказ до портов; нет проекта или карты, отказ журнала, карты или веток и сбой — ошибка как есть.
func TestListMapComments_Refused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	listed := func(m ucMocks) {
		m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
	}
	journaled := func(m ucMocks) {
		listed(m)
		m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(&exchange.Journal{}, nil).Once()
	}
	tests := []struct {
		name    string
		ctx     context.Context
		arrange func(m ucMocks)
		want    error
	}{
		{"client", identitytest.Client("u1"), func(ucMocks) {}, &policy.ForbiddenError{}},
		{"no identity", context.Background(), func(ucMocks) {}, &policy.ForbiddenError{}},
		{"no project", identitytest.Admin("a1"), func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return(nil, exchange.ErrNotFound).Once()
		}, exchange.ErrNotFound},
		{"no map", identitytest.Admin("a1"), func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}}, nil).Once()
		}, exchange.ErrMapNotFound},
		{"journal", identitytest.Admin("a1"), func(m ucMocks) {
			listed(m)
			m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(nil, exchange.ErrMapNotFound).Once()
		}, exchange.ErrMapNotFound},
		{"map", identitytest.Admin("a1"), func(m ucMocks) {
			journaled(m)
			m.mapRead.EXPECT().Refs(mock.Anything, "p1", "clinic").Return(nil, exchange.ErrInvalidMapFiles).Once()
		}, exchange.ErrInvalidMapFiles},
		{"threads", identitytest.Admin("a1"), func(m ucMocks) {
			journaled(m)
			m.mapRead.EXPECT().Refs(mock.Anything, "p1", "clinic").Return([]string{}, nil).Once()
			m.threads.EXPECT().Comments(mock.Anything, "p1", "clinic", exchange.CommentFilter{}).Return(nil, failure).Once()
		}, failure},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			tc.arrange(m)

			got, err := uc.ListMapComments(tc.ctx, "p1", "clinic", exchange.CommentFilter{})

			var forbidden *policy.ForbiddenError
			if errors.As(tc.want, &forbidden) {
				require.ErrorAs(t, err, &forbidden)
			} else {
				require.ErrorIs(t, err, tc.want)
			}
			require.Nil(t, got)
		})
	}
}
