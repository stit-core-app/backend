package http_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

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

// commentRequest — ключ запроса записей комментария в кейсах.
const commentRequest = "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0b"

// Новая ветка, ответ и состояние: тело — в usecase как есть, ответ — ветка в форме листа комментариев.
func TestCommentWrites_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	seen := time.Date(2026, 12, 1, 9, 30, 0, 123456000, time.UTC)
	at := "2026-12-03T05:00:00Z"
	open := &exchange.CommentThread{
		N: 7, Ref: "xpm:point:clinic/1", Field: "name", State: "открыт", Posts: []exchange.CommentPost{{By: "Аналитик", At: at, Text: "Кто?"}},
	}
	uc.EXPECT().PostComment(mock.Anything, exchange.PostCommentInput{
		ProjectID: "p1", Slug: "clinic", Ref: "xpm:point:clinic/1", Field: "name", Text: "Кто?", Seen: &seen, RequestID: commentRequest,
	}).Return(open, nil).Once()
	uc.EXPECT().ReplyComment(mock.Anything, exchange.ReplyCommentInput{
		ProjectID: "p1", Slug: "clinic", N: 7, Text: "Колл-центр", RequestID: commentRequest,
	}).Return(&exchange.CommentThread{N: 7, Ref: "xpm:map:clinic", State: "открыт", Removed: true, Posts: []exchange.CommentPost{
		{By: "Аналитик", At: at, Text: "Кто?"}, {By: "агент", At: at, Text: "Колл-центр"},
	}}, nil).Once()
	uc.EXPECT().SetCommentState(mock.Anything, exchange.CommentStateInput{ProjectID: "p1", Slug: "clinic", N: 7, State: "решён", Seen: &seen}).
		Return(&exchange.CommentThread{
			N: 7, Ref: "xpm:map:clinic", State: "решён", Resolved: &exchange.CommentStamp{By: "Аналитик", At: at},
			Posts: []exchange.CommentPost{{By: "Аналитик", At: at, Text: "Кто?"}},
		}, nil).Once()
	api := setup(t, uc)
	path := "/api/projects/p1/maps/clinic/comments"

	posted := api.PostCtx(identitytest.Admin("a1"), path, strings.NewReader(`{"ref":"xpm:point:clinic/1","field":"name",`+
		`"text":"Кто?","seen_load":"2026-12-01T09:30:00.123456Z","request_id":"`+commentRequest+`"}`))
	replied := api.PostCtx(identitytest.Admin("a1"), path+"/7/posts", strings.NewReader(`{"text":"Колл-центр","seen_load":null,`+
		`"request_id":"`+commentRequest+`"}`))
	resolved := api.PostCtx(identitytest.Admin("a1"), path+"/7/state", strings.NewReader(`{"state":"решён",`+
		`"seen_load":"2026-12-01T09:30:00.123456Z"}`))

	handlertest.AssertStatus(t, posted, http.StatusOK)
	require.JSONEq(t, `{"data":{"id":7,"ref":"xpm:point:clinic/1","field":"name","state":"открыт","posts":[`+
		`{"by":"Аналитик","at":"2026-12-03T05:00:00Z","text":"Кто?"}],"replies":0,"element_removed":false}}`, posted.Body.String())
	handlertest.AssertStatus(t, replied, http.StatusOK)
	require.JSONEq(t, `{"data":{"id":7,"ref":"xpm:map:clinic","state":"открыт","posts":[`+
		`{"by":"Аналитик","at":"2026-12-03T05:00:00Z","text":"Кто?"},{"by":"агент","at":"2026-12-03T05:00:00Z","text":"Колл-центр"}],`+
		`"replies":1,"element_removed":true}}`, replied.Body.String())
	handlertest.AssertStatus(t, resolved, http.StatusOK)
	require.JSONEq(t, `{"data":{"id":7,"ref":"xpm:map:clinic","state":"решён","resolved":{"by":"Аналитик","at":"2026-12-03T05:00:00Z"},`+
		`"posts":[{"by":"Аналитик","at":"2026-12-03T05:00:00Z","text":"Кто?"}],"replies":0,"element_removed":false}}`,
		resolved.Body.String())
}

// Отказы записей комментария — коды контракта со статусами.
func TestCommentWrites_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{exchange.ErrCommentNotFound, http.StatusNotFound, "COMMENT_NOT_FOUND"},
		{exchange.ErrInvalidPost, http.StatusUnprocessableEntity, "COMMENT_INVALID_POST"},
		{exchange.ErrAlreadyResolved, http.StatusConflict, "COMMENT_ALREADY_RESOLVED"},
		{exchange.ErrNotResolved, http.StatusConflict, "COMMENT_NOT_RESOLVED"},
		{exchange.ErrRestoreUnavailable, http.StatusConflict, "COMMENT_RESTORE_UNAVAILABLE"},
		{exchange.ErrReadOnly, http.StatusConflict, "EXCHANGE_MAP_READ_ONLY"},
		{exchange.ErrStaleView, http.StatusConflict, "EXCHANGE_MAP_VIEW_STALE"},
		{exchange.ErrFilesDiverged, http.StatusConflict, "EXCHANGE_MAP_FILES_CHANGED"},
		{exchange.ErrNoSignature, http.StatusConflict, "EXCHANGE_NO_SIGNATURE"},
		{exchange.ErrStrategyUnavailable, http.StatusServiceUnavailable, "EXCHANGE_STRATEGY_UNAVAILABLE"},
	}
	for _, tc := range tests {
		t.Run(tc.code, func(t *testing.T) {
			t.Parallel()
			uc := mocks.NewMockUsecase(t)
			uc.EXPECT().PostComment(mock.Anything, mock.Anything).Return(nil, tc.err).Once()
			uc.EXPECT().ReplyComment(mock.Anything, mock.Anything).Return(nil, tc.err).Once()
			uc.EXPECT().SetCommentState(mock.Anything, mock.Anything).Return(nil, tc.err).Once()
			uc.EXPECT().DeleteComment(mock.Anything, mock.Anything).Return(tc.err).Once()
			uc.EXPECT().RestoreComment(mock.Anything, mock.Anything).Return(nil, tc.err).Once()
			api := setup(t, uc)
			path := "/api/projects/p1/maps/clinic/comments"

			for _, resp := range []*httptest.ResponseRecorder{
				api.PostCtx(identitytest.Admin("a1"), path, strings.NewReader(`{"ref":"xpm:map:clinic","text":"?",`+
					`"seen_load":null,"request_id":"`+commentRequest+`"}`)),
				api.PostCtx(identitytest.Admin("a1"), path+"/1/posts", strings.NewReader(`{"text":"?","seen_load":null,`+
					`"request_id":"`+commentRequest+`"}`)),
				api.PostCtx(identitytest.Admin("a1"), path+"/1/state", strings.NewReader(`{"state":"открыт","seen_load":null}`)),
				api.DeleteCtx(identitytest.Admin("a1"), path+"/1"),
				api.PostCtx(identitytest.Admin("a1"), path+"/1/restore", strings.NewReader(`{"seen_load":null}`)),
			} {
				handlertest.AssertAPIError(t, resp, tc.status, tc.code)
			}
		})
	}
}

// Тело не по схеме — 422 до usecase: пустой текст, ключ не UUID, номер ветки меньше 1, состояние не из двух.
func TestCommentWrites_SchemaRefuses(t *testing.T) {
	t.Parallel()
	api := setup(t, mocks.NewMockUsecase(t))
	path := "/api/projects/p1/maps/clinic/comments"
	for _, tc := range []struct{ path, body string }{
		{path, `{"ref":"xpm:map:clinic","text":"","seen_load":null,"request_id":"` + commentRequest + `"}`},
		{path, `{"ref":"xpm:map:clinic","text":"?","seen_load":null,"request_id":"ключ"}`},
		{path + "/0/posts", `{"text":"?","seen_load":null,"request_id":"` + commentRequest + `"}`},
		{path + "/1/state", `{"state":"закрыт","seen_load":null}`},
		{path + "/0/restore", `{"seen_load":null}`},
	} {
		resp := api.PostCtx(identitytest.Admin("a1"), tc.path, strings.NewReader(tc.body))
		handlertest.AssertStatus(t, resp, http.StatusUnprocessableEntity)
	}
	for _, p := range []string{path + "/0", path + "/1?seen_load=" + url.QueryEscape("вчера")} {
		handlertest.AssertStatus(t, api.DeleteCtx(identitytest.Admin("a1"), p), http.StatusUnprocessableEntity)
	}
}

// Удаление — 204 без тела, seen_load — из строки запроса, нет его — карту не загружали; возврат — ветка в форме листа
// комментариев.
func TestDeleteRestoreComment_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	seen := time.Date(2026, 12, 1, 9, 30, 0, 123456000, time.UTC)
	uc.EXPECT().DeleteComment(mock.Anything, exchange.CommentRefInput{ProjectID: "p1", Slug: "clinic", N: 7, Seen: &seen}).Return(nil).Once()
	uc.EXPECT().DeleteComment(mock.Anything, exchange.CommentRefInput{ProjectID: "p1", Slug: "clinic", N: 8}).Return(nil).Once()
	uc.EXPECT().RestoreComment(mock.Anything, exchange.CommentRefInput{ProjectID: "p1", Slug: "clinic", N: 7, Seen: &seen}).
		Return(&exchange.CommentThread{
			N: 7, Ref: "xpm:map:clinic", State: "открыт", Posts: []exchange.CommentPost{{By: "Аналитик", At: "2026-12-03T05:00:00Z", Text: "Кто?"}},
		}, nil).Once()
	api := setup(t, uc)
	path := "/api/projects/p1/maps/clinic/comments"

	deleted := api.DeleteCtx(identitytest.Admin("a1"), path+"/7?seen_load="+url.QueryEscape("2026-12-01T09:30:00.123456Z"))
	unloaded := api.DeleteCtx(identitytest.Admin("a1"), path+"/8")
	restored := api.PostCtx(identitytest.Admin("a1"), path+"/7/restore", strings.NewReader(`{"seen_load":"2026-12-01T09:30:00.123456Z"}`))

	handlertest.AssertStatus(t, deleted, http.StatusNoContent)
	require.Empty(t, deleted.Body.String())
	handlertest.AssertStatus(t, unloaded, http.StatusNoContent)
	handlertest.AssertStatus(t, restored, http.StatusOK)
	require.JSONEq(t, `{"data":{"id":7,"ref":"xpm:map:clinic","state":"открыт","posts":[`+
		`{"by":"Аналитик","at":"2026-12-03T05:00:00Z","text":"Кто?"}],"replies":0,"element_removed":false}}`, restored.Body.String())
}
