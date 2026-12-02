package http_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/exchange/delivery/http/mocks"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/testkit/handlertest"
)

// Лист правок: отбор и страница — в usecase как есть, у правки без статуса state — null, у неразобранной разбора нет,
// пустые списки — [], а не null.
func TestListMapChanges_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	at := "2026-12-02T10:00:00+03:00"
	uc.EXPECT().ListMapChanges(mock.Anything, "p1", "clinic", exchange.ChangeFilter{
		States: []string{"допущение", "столкновение"}, Ref: "xpm:point:clinic/1", Desc: true,
	}, paging.Page{Number: 2, Size: 50}).Return(&exchange.MapChanges{
		Version: 8, Counts: exchange.ChangeCounts{Pending: 2, Assumed: 1, Collisions: 1, Confirmed: 2, Rejected: 1, Matched: 3},
		Changes: []exchange.ListedChange{
			{
				N: 2, At: at, By: "агент", Action: "edit", State: "подтверждено",
				Items: []exchange.ChangeItem{{
					Ref: "xpm:point:clinic/1", Field: "name", Op: "изменение", Before: json.RawMessage(`"Прийти"`),
					After: json.RawMessage(`"Прийти к врачу"`),
				}},
				Decided: &exchange.ChangeDecision{N: 4, By: "Аналитик", At: at, From: "допущение"},
			},
			{N: 4, At: at, By: "Аналитик", Action: "confirm", Decides: []int{2}},
		},
	}, nil).Once()
	uc.EXPECT().ListMapChanges(mock.Anything, "p1", "clinic", exchange.ChangeFilter{}, paging.Page{Number: 1, Size: 20}).
		Return(&exchange.MapChanges{Changes: []exchange.ListedChange{}}, nil).Once()
	api := setup(t, uc)
	query := url.Values{"state": {"допущение,столкновение"}, "ref": {"xpm:point:clinic/1"}, "order": {"desc"}, "page": {"2"}, "size": {"50"}}

	resp := api.GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/changes?"+query.Encode())
	empty := api.GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/changes")

	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.JSONEq(t, `{"data":{"map":"clinic","version":8,`+
		`"counts":{"pending":2,"assumed":1,"collisions":1,"confirmed":2,"rejected":1,"matched":3},"changes":[`+
		`{"n":2,"at":"2026-12-02T10:00:00+03:00","by":"агент","action":"edit","state":"подтверждено",`+
		`"items":[{"ref":"xpm:point:clinic/1","field":"name","op":"изменение","before":"Прийти","after":"Прийти к врачу"}],`+
		`"decided":{"n":4,"by":"Аналитик","at":"2026-12-02T10:00:00+03:00","from":"допущение"},"decides":[]},`+
		`{"n":4,"at":"2026-12-02T10:00:00+03:00","by":"Аналитик","action":"confirm","state":null,"items":[],"decides":[2]}]},`+
		`"page":2,"size":50}`, resp.Body.String())
	handlertest.AssertStatus(t, empty, http.StatusOK)
	require.JSONEq(t, `{"data":{"map":"clinic","version":0,`+
		`"counts":{"pending":0,"assumed":0,"collisions":0,"confirmed":0,"rejected":0,"matched":0},"changes":[]},`+
		`"page":1,"size":20}`, empty.Body.String())
}

// Ошибки листа правок — коды и статусы таблицы exchange; запрос не по схеме — отказ до usecase.
func TestListMapChanges_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"no project", exchange.ErrNotFound, http.StatusNotFound, "EXCHANGE_PROJECT_NOT_FOUND"},
		{"no map", exchange.ErrMapNotFound, http.StatusNotFound, "EXCHANGE_MAP_NOT_FOUND"},
		{"invalid file", exchange.ErrInvalidMapFiles, http.StatusUnprocessableEntity, "EXCHANGE_INVALID_MAP_FILES"},
		{"format", exchange.ErrFormatVersionMismatch, http.StatusUnprocessableEntity, "EXCHANGE_FORMAT_VERSION_MISMATCH"},
		{"forbidden", &policy.ForbiddenError{Reason: "admin only"}, http.StatusForbidden, "FORBIDDEN"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc := mocks.NewMockUsecase(t)
			uc.EXPECT().ListMapChanges(mock.Anything, "p1", "clinic", mock.Anything, mock.Anything).Return(nil, tc.err).Once()
			resp := setup(t, uc).GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/changes")
			handlertest.AssertAPIError(t, resp, tc.status, tc.code)
		})
	}
	api := setup(t, mocks.NewMockUsecase(t))
	for _, query := range []string{"state=" + url.QueryEscape("черновик"), "order=new", "size=101", "page=0", "ref=" + url.QueryEscape("точка 1")} {
		handlertest.AssertStatus(t, api.GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/changes?"+query),
			http.StatusUnprocessableEntity)
	}
}
