package http_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/exchange/delivery/http/mocks"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core/golibinfra/testkit/handlertest"
)

// Комментарии карты: отбор — в usecase как есть; у ветки — число ответов и отметка удалённого элемента, поле и кто
// решил — только когда есть; пустой лист — [], а не null.
func TestListMapComments_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	at := "2026-11-29T14:05:00+03:00"
	uc.EXPECT().ListMapComments(mock.Anything, "p1", "clinic", exchange.CommentFilter{Ref: "xpm:point:clinic/1", State: "решён"}).
		Return(&exchange.MapComments{Open: 3, Resolved: 1, Threads: []exchange.CommentThread{{
			N: 4, Ref: "xpm:point:clinic/1", Field: "name", State: "решён", Removed: true,
			Resolved: &exchange.CommentStamp{By: "Аналитик", At: at},
			Posts:    []exchange.CommentPost{{By: "агент", At: at, Text: "Кто звонит?"}, {By: "Аналитик", At: at, Text: "Колл-центр"}},
		}}}, nil).Once()
	uc.EXPECT().ListMapComments(mock.Anything, "p1", "clinic", exchange.CommentFilter{}).
		Return(&exchange.MapComments{Open: 1, Threads: []exchange.CommentThread{{
			N: 1, Ref: "xpm:map:clinic", State: "открыт", Posts: []exchange.CommentPost{{By: "агент", At: at, Text: "Где этапы?"}},
		}}}, nil).Once()
	api := setup(t, uc)
	query := url.Values{"ref": {"xpm:point:clinic/1"}, "state": {"решён"}}

	resp := api.GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/comments?"+query.Encode())
	all := api.GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/comments")

	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.JSONEq(t, `{"data":{"map":"clinic","counts":{"open":3,"resolved":1},"threads":[`+
		`{"id":4,"ref":"xpm:point:clinic/1","field":"name","state":"решён",`+
		`"resolved":{"by":"Аналитик","at":"2026-11-29T14:05:00+03:00"},"posts":[`+
		`{"by":"агент","at":"2026-11-29T14:05:00+03:00","text":"Кто звонит?"},`+
		`{"by":"Аналитик","at":"2026-11-29T14:05:00+03:00","text":"Колл-центр"}],"replies":1,"element_removed":true}]}}`,
		resp.Body.String())
	handlertest.AssertStatus(t, all, http.StatusOK)
	require.JSONEq(t, `{"data":{"map":"clinic","counts":{"open":1,"resolved":0},"threads":[`+
		`{"id":1,"ref":"xpm:map:clinic","state":"открыт","posts":[{"by":"агент","at":"2026-11-29T14:05:00+03:00","text":"Где этапы?"}],`+
		`"replies":0,"element_removed":false}]}}`, all.Body.String())
}

// Ошибка usecase — по таблице операции: карты нет — 404.
func TestListMapComments_Errors(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().ListMapComments(mock.Anything, "p1", "clinic", exchange.CommentFilter{}).Return(nil, exchange.ErrMapNotFound).Once()

	resp := setup(t, uc).GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/comments")

	handlertest.AssertAPIError(t, resp, http.StatusNotFound, "EXCHANGE_MAP_NOT_FOUND")
}

// Отбор не по схеме — 422 до usecase: состояние не из двух, адрес не по канону.
func TestListMapComments_SchemaRefuses(t *testing.T) {
	t.Parallel()
	api := setup(t, mocks.NewMockUsecase(t))
	for _, query := range []string{"state=закрыт", "ref=" + url.QueryEscape("point 1")} {
		resp := api.GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/comments?"+query)
		handlertest.AssertStatus(t, resp, http.StatusUnprocessableEntity)
	}
}
