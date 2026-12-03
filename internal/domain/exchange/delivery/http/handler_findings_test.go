package http_test

import (
	"net/http"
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

var (
	auditItem = exchange.FindingItem{
		MapFinding: exchange.MapFinding{
			FindingKey: exchange.FindingKey{Code: "XPM-A12", Ref: "xpm:point:clinic/3", Field: "name"}, Audit: "xpm-audit",
			Lens: "point-cut", Severity: "предупреждение", Title: "Точка названа действием", Risk: "Клиент не узнает шаг",
			Suggestion: "Назовите точку словами клиента", Evidence: "point 3", At: "2026-12-03T01:40:00+03:00", State: "принята",
			Decided: &exchange.FindingDecision{By: "Аналитик", At: "2026-12-03T01:55:00Z", Why: "Так назвал владелец"}, InFile: true,
		},
		Kind: exchange.FindingAudit, Closing: exchange.ClosingAnswer,
	}
	checkItem = exchange.FindingItem{
		MapFinding: exchange.MapFinding{
			FindingKey: exchange.FindingKey{Code: "XPM-C02", Ref: "xpm:point:clinic/5"}, Audit: "xpm.py", Lens: "check",
			Severity: "ошибка", Title: "XPM-C02 point 5: нет канала", At: "2026-12-03T01:41:07Z", State: "править",
			Decided: &exchange.FindingDecision{By: "агент", At: "2026-12-03T02:00:00Z"}, Machine: true,
		},
		Kind: exchange.FindingCheck, Closing: exchange.ClosingFix,
	}
	auditJSON = `{"kind":"audit","code":"XPM-A12","ref":"xpm:point:clinic/3","field":"name","audit":"xpm-audit",` +
		`"lens":"point-cut","severity":"предупреждение","title":"Точка названа действием","risk":"Клиент не узнает шаг",` +
		`"suggestion":"Назовите точку словами клиента","evidence":"point 3","at":"2026-12-03T01:40:00+03:00",` +
		`"state":"принята","decided":{"by":"Аналитик","at":"2026-12-03T01:55:00Z","why":"Так назвал владелец"},"closing":"answer"}`
	checkJSON = `{"kind":"check","code":"XPM-C02","ref":"xpm:point:clinic/5","audit":"xpm.py","lens":"check",` +
		`"severity":"ошибка","title":"XPM-C02 point 5: нет канала","at":"2026-12-03T01:41:07Z","state":"править",` +
		`"decided":{"by":"агент","at":"2026-12-03T02:00:00Z"},"closing":"fix"}`
)

// Список: сколько ждут ответа, итог проверки карты, прогоны аудита и находки; поле, тексты аудита и причина — только
// если есть; проверки не было — поля check нет.
func TestListMapFindings_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().ListMapFindings(mock.Anything, "p1", "clinic").Return(&exchange.FindingsView{
		Open: 0, Check: &exchange.MapCheck{Revision: 12, CheckedAt: time.Date(2026, 12, 3, 1, 41, 7, 0, time.UTC)},
		Audits:   []exchange.FindingRun{{Audit: "xpm-audit", Lens: "point-cut", At: "2026-12-03T01:40:00+03:00"}},
		Findings: []exchange.FindingItem{checkItem, auditItem},
	}, nil).Once()
	uc.EXPECT().ListMapFindings(mock.Anything, "p1", "atlas").Return(&exchange.FindingsView{
		Audits: []exchange.FindingRun{}, Findings: []exchange.FindingItem{},
	}, nil).Once()
	api := setup(t, uc)

	resp := api.GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/findings")
	empty := api.GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/atlas/findings")

	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.JSONEq(t, `{"data":{"open":0,"check":{"checked_at":"2026-12-03T01:41:07Z","revision":12},`+
		`"audits":[{"audit":"xpm-audit","lens":"point-cut","at":"2026-12-03T01:40:00+03:00"}],`+
		`"findings":[`+checkJSON+`,`+auditJSON+`]}}`, resp.Body.String())
	handlertest.AssertStatus(t, empty, http.StatusOK)
	require.JSONEq(t, `{"data":{"open":0,"audits":[],"findings":[]}}`, empty.Body.String())
}

const syncBody = `{"lenses":["point-cut","channels"],"refs":["xpm:point:clinic/3"],"at":"2026-12-03T01:40:00+03:00",` +
	`"seen_load":"2026-12-02T10:00:00Z","findings":[{"ref":"xpm:point:clinic/3","field":"name","lens":"point-cut",` +
	`"code":"XPM-A12","severity":"предупреждение","title":"t","risk":"r","suggestion":"s","evidence":"e"}]}`

// Прогон аудита: аудит — из пути, тело — полями прогона; ответ — ключи по спискам, kept — находками, как в списке.
func TestSyncAuditFindings_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	seen := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	key := exchange.FindingKey{Code: "XPM-A12", Ref: "xpm:point:clinic/3", Field: "name"}
	uc.EXPECT().SyncAuditFindings(mock.Anything, mock.MatchedBy(func(in exchange.SyncFindingsInput) bool {
		return in.Seen != nil && in.Seen.Equal(seen) && strings.Join(in.Lenses, ",") == "point-cut,channels" &&
			in.ProjectID == "p1" && in.Slug == "clinic" && in.Audit == "xpm-audit" && in.At == "2026-12-03T01:40:00+03:00" &&
			len(in.Refs) == 1 && in.Refs[0] == "xpm:point:clinic/3" && len(in.Findings) == 1 && in.Findings[0] == exchange.RunFinding{
			FindingKey: key, Lens: "point-cut", Severity: "предупреждение", Title: "t", Risk: "r", Suggestion: "s", Evidence: "e",
		}
	})).Return(&exchange.FindingsSync{
		Added: []exchange.FindingKey{key}, Updated: []exchange.FindingKey{}, Removed: []exchange.FindingKey{{Code: "XPM-A01", Ref: "xpm:point:clinic/1"}},
		Kept: []exchange.FindingItem{auditItem}, Lost: []exchange.FindingKey{}, Taken: []exchange.FindingKey{}, Neighbor: []exchange.FindingKey{},
		Report: []exchange.FindingKey{},
	}, nil).Once()

	resp := setup(t, uc).PutCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/findings/xpm-audit", strings.NewReader(syncBody))

	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.JSONEq(t, `{"data":{"added":[{"code":"XPM-A12","ref":"xpm:point:clinic/3","field":"name"}],"updated":[],`+
		`"removed":[{"code":"XPM-A01","ref":"xpm:point:clinic/1"}],"kept":[`+auditJSON+`],"lost":[],"taken":[],`+
		`"neighbor":[],"report":[]}}`, resp.Body.String())
}

// Прогон без границ и без отметки загрузки — refs nil, seen nil.
func TestSyncAuditFindings_WholeMap(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().SyncAuditFindings(mock.Anything, exchange.SyncFindingsInput{
		ProjectID: "p1", Slug: "clinic", Audit: "xpm-audit", Lenses: []string{"point-cut"}, At: "2026-12-03T01:40:00Z",
		Findings: []exchange.RunFinding{},
	}).Return(&exchange.FindingsSync{
		Added: []exchange.FindingKey{}, Updated: []exchange.FindingKey{}, Removed: []exchange.FindingKey{}, Kept: []exchange.FindingItem{},
		Lost: []exchange.FindingKey{}, Taken: []exchange.FindingKey{}, Neighbor: []exchange.FindingKey{}, Report: []exchange.FindingKey{},
	}, nil).Once()
	body := `{"lenses":["point-cut"],"at":"2026-12-03T01:40:00Z","seen_load":null,"findings":[]}`

	resp := setup(t, uc).PutCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/findings/xpm-audit", strings.NewReader(body))

	handlertest.AssertStatus(t, resp, http.StatusOK)
}

// Отказы прогона — коды контракта: не по форме, ворота записи, утилита.
func TestSyncAuditFindings_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{exchange.ErrFindingInvalid, http.StatusUnprocessableEntity, "FINDING_INVALID"},
		{exchange.ErrMapNotFound, http.StatusNotFound, "EXCHANGE_MAP_NOT_FOUND"},
		{exchange.ErrReadOnly, http.StatusConflict, "EXCHANGE_MAP_READ_ONLY"},
		{exchange.ErrFilesDiverged, http.StatusConflict, "EXCHANGE_MAP_FILES_CHANGED"},
		{exchange.ErrStaleView, http.StatusConflict, "EXCHANGE_MAP_VIEW_STALE"},
		{exchange.ErrLayerUtilityFailed, http.StatusBadGateway, "EXCHANGE_LAYER_UTILITY_FAILED"},
	}
	for _, tc := range tests {
		t.Run(tc.code, func(t *testing.T) {
			t.Parallel()
			uc := mocks.NewMockUsecase(t)
			uc.EXPECT().SyncAuditFindings(mock.Anything, mock.Anything).Return(nil, tc.err).Once()

			resp := setup(t, uc).PutCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/findings/xpm-audit", strings.NewReader(syncBody))

			handlertest.AssertAPIError(t, resp, tc.status, tc.code)
		})
	}
}

// Ответ: ключ находки — code, ref и field (null — без поля), ответ и причина; в ответе — находка, как в списке.
func TestAnswerFinding_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	seen := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	uc.EXPECT().AnswerFinding(mock.Anything, mock.MatchedBy(func(in exchange.AnswerFindingInput) bool {
		return in.Seen != nil && in.Seen.Equal(seen) && in.ProjectID == "p1" && in.Slug == "clinic" &&
			in.FindingKey == exchange.FindingKey{Code: "XPM-C02", Ref: "xpm:point:clinic/5"} && in.Answer == "править" && in.Why == ""
	})).Return(&checkItem, nil).Once()
	uc.EXPECT().AnswerFinding(mock.Anything, exchange.AnswerFindingInput{
		ProjectID: "p1", Slug: "clinic", FindingKey: exchange.FindingKey{Code: "XPM-A12", Ref: "xpm:point:clinic/3", Field: "name"},
		Answer: "принята", Why: "Так назвал владелец",
	}).Return(&auditItem, nil).Once()
	api := setup(t, uc)

	fix := api.PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/findings/answer", strings.NewReader(
		`{"code":"XPM-C02","ref":"xpm:point:clinic/5","field":null,"answer":"править","seen_load":"2026-12-02T10:00:00Z"}`,
	))
	accept := api.PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/findings/answer", strings.NewReader(
		`{"code":"XPM-A12","ref":"xpm:point:clinic/3","field":"name","answer":"принята","why":"Так назвал владелец","seen_load":null}`,
	))

	handlertest.AssertStatus(t, fix, http.StatusOK)
	require.JSONEq(t, `{"data":`+checkJSON+`}`, fix.Body.String())
	handlertest.AssertStatus(t, accept, http.StatusOK)
	require.JSONEq(t, `{"data":`+auditJSON+`}`, accept.Body.String())
}

// Отказы ответа — коды контракта; ответ не из словаря — 422 схемы до usecase.
func TestAnswerFinding_Errors(t *testing.T) {
	t.Parallel()
	body := `{"code":"XPM-A12","ref":"xpm:point:clinic/3","answer":"ложная","seen_load":null}`
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{exchange.ErrFindingWhyRequired, http.StatusUnprocessableEntity, "FINDING_WHY_REQUIRED"},
		{exchange.ErrFindingNotFound, http.StatusNotFound, "FINDING_NOT_FOUND"},
		{exchange.ErrFindingInvalid, http.StatusUnprocessableEntity, "FINDING_INVALID"},
		{exchange.ErrNoSignature, http.StatusConflict, "EXCHANGE_NO_SIGNATURE"},
		{exchange.ErrFilesDiverged, http.StatusConflict, "EXCHANGE_MAP_FILES_CHANGED"},
		{exchange.ErrFindingAnswerNotAllowed, http.StatusConflict, "FINDING_ANSWER_NOT_ALLOWED"},
		{exchange.ErrLayerUtilityFailed, http.StatusBadGateway, "EXCHANGE_LAYER_UTILITY_FAILED"},
	}
	for _, tc := range tests {
		t.Run(tc.code, func(t *testing.T) {
			t.Parallel()
			uc := mocks.NewMockUsecase(t)
			uc.EXPECT().AnswerFinding(mock.Anything, mock.Anything).Return(nil, tc.err).Once()

			resp := setup(t, uc).PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/findings/answer", strings.NewReader(body))

			handlertest.AssertAPIError(t, resp, tc.status, tc.code)
		})
	}
	resp := setup(t, mocks.NewMockUsecase(t)).PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/findings/answer",
		strings.NewReader(strings.Replace(body, "ложная", "закрыта", 1)))
	handlertest.AssertStatus(t, resp, http.StatusUnprocessableEntity)
}

// Карты нет в базе — 404, как у карты.
func TestListMapFindings_NoMap(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().ListMapFindings(mock.Anything, "p1", "clinic").Return(nil, exchange.ErrMapNotFound).Once()

	resp := setup(t, uc).GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/findings")

	handlertest.AssertAPIError(t, resp, http.StatusNotFound, "EXCHANGE_MAP_NOT_FOUND")
}
