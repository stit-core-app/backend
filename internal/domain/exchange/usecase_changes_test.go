package exchange_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

// Лист правок — журнал карты по отбору как есть: отбор и страница уходят в журнал без правки.
func TestListMapChanges(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	filter := exchange.ChangeFilter{States: []string{"допущение", "столкновение"}, Ref: "xpm:point:clinic/1", Desc: true}
	page := paging.Page{Number: 2, Size: 5}
	want := &exchange.MapChanges{Version: 8, Counts: exchange.ChangeCounts{Pending: 2, Assumed: 1, Collisions: 1, Matched: 1}}
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}, clinicFolder}, nil).Once()
	m.journal.EXPECT().List(mock.Anything, "p1", "clinic", filter, page).Return(want, nil).Once()

	got, err := uc.ListMapChanges(identitytest.Admin("a1"), "p1", "clinic", filter, page)

	require.NoError(t, err)
	require.Same(t, want, got)
}

// Не админ — отказ до портов; нет проекта или карты, отказ журнала и сбой — ошибка, как у карты.
func TestListMapChanges_Refused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	tests := []struct {
		name    string
		ctx     context.Context
		arrange func(m ucMocks)
		want    error
	}{
		{"client", identitytest.Client("c1"), func(ucMocks) {}, &policy.ForbiddenError{}},
		{"anonymous", context.Background(), func(ucMocks) {}, &policy.ForbiddenError{}},
		{"no project", identitytest.Admin("a1"), func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return(nil, exchange.ErrNotFound).Once()
		}, exchange.ErrNotFound},
		{"no map", identitytest.Admin("a1"), func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}}, nil).Once()
		}, exchange.ErrMapNotFound},
		{"journal", identitytest.Admin("a1"), func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
			m.journal.EXPECT().List(mock.Anything, "p1", "clinic", exchange.ChangeFilter{}, paging.Page{}).Return(nil, failure).Once()
		}, failure},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			tc.arrange(m)
			_, err := uc.ListMapChanges(tc.ctx, "p1", "clinic", exchange.ChangeFilter{}, paging.Page{})
			var forbidden *policy.ForbiddenError
			if errors.As(tc.want, &forbidden) {
				require.ErrorAs(t, err, &forbidden)
				return
			}
			require.ErrorIs(t, err, tc.want)
		})
	}
}
