package http_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	exchangehttp "git.stit.tech/stit-core-app/backend/internal/domain/exchange/delivery/http"
	"git.stit.tech/stit-core-app/backend/internal/domain/exchange/delivery/http/mocks"
	"git.stit.tech/stit-core-app/backend/internal/platform/authgate"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/testkit/handlertest"
)

func setup(t *testing.T, uc *mocks.MockUsecase) handlertest.API {
	t.Helper()
	return handlertest.NewAPI(t, func(api huma.API) {
		exchangehttp.Register(api, exchangehttp.NewHandler(uc))
	}, handlertest.WithSecuritySchemes(authgate.CookieScheme(identitytest.Extract)))
}

type findingView struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	File     string `json:"file"`
}

type mapView struct {
	Map      string        `json:"map"`
	Outcome  string        `json:"outcome"`
	Findings []findingView `json:"findings"`
}

func TestLoadProject_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().LoadProject(mock.Anything, "p1").Return(&exchange.LoadReport{Maps: []exchange.MapLoad{
		{Slug: "atlas", Outcome: exchange.OutcomeInBase, Findings: []exchange.Finding{}},
		{Slug: "clinic", Outcome: exchange.OutcomeLoaded, Findings: []exchange.Finding{
			{Code: "XPM-W01", Severity: "warning", Message: "нет этапов", File: "docs/xpm/clinic/map.yaml"},
		}},
	}}, nil).Once()

	resp := setup(t, uc).PostCtx(identitytest.Admin("a1"), "/api/projects/p1/load")

	handlertest.AssertStatus(t, resp, http.StatusOK)
	var body struct {
		Data struct {
			Maps []mapView `json:"maps"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
	require.Equal(t, []mapView{
		{Map: "atlas", Outcome: "in-base", Findings: []findingView{}},
		{Map: "clinic", Outcome: "loaded", Findings: []findingView{
			{Code: "XPM-W01", Severity: "warning", Message: "нет этапов", File: "docs/xpm/clinic/map.yaml"},
		}},
	}, body.Data.Maps)
}

func TestLoadProject_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"no project", exchange.ErrNotFound, http.StatusNotFound, "EXCHANGE_PROJECT_NOT_FOUND"},
		{"unavailable", exchange.ErrStrategyUnavailable, http.StatusServiceUnavailable, "EXCHANGE_STRATEGY_UNAVAILABLE"},
		{"format", exchange.ErrFormatVersionMismatch, http.StatusUnprocessableEntity, "EXCHANGE_FORMAT_VERSION_MISMATCH"},
		{"check failed", exchange.ErrLayerCheckFailed, http.StatusUnprocessableEntity, "EXCHANGE_LAYER_CHECK_FAILED"},
		{"utility failed", exchange.ErrLayerUtilityFailed, http.StatusBadGateway, "EXCHANGE_LAYER_UTILITY_FAILED"},
		{"invalid files", exchange.ErrInvalidMapFiles, http.StatusUnprocessableEntity, "EXCHANGE_INVALID_MAP_FILES"},
		{"files changed", exchange.ErrFilesChanged, http.StatusConflict, "EXCHANGE_FILES_CHANGED"},
		{"forbidden", &policy.ForbiddenError{Reason: "admin only"}, http.StatusForbidden, "FORBIDDEN"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc := mocks.NewMockUsecase(t)
			uc.EXPECT().LoadProject(mock.Anything, "p1").Return(nil, tc.err).Once()

			resp := setup(t, uc).PostCtx(identitytest.Admin("a1"), "/api/projects/p1/load")

			handlertest.AssertAPIError(t, resp, tc.status, tc.code)
		})
	}
}

var (
	at     = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clinic = exchange.MapSummary{Slug: "clinic", Name: "Запись к врачу", Status: "draft", Version: 4, Folder: exchange.Folder{
		Access: "editable", Sync: "ok", Loaded: &exchange.Stamp{By: "агент", At: at},
	}}
	clinicJS = `{"map":"clinic","ref":"xpm:map:clinic","name":"Запись к врачу","status":"draft","version":4,` +
		`"folder":{"access":"editable","sync":"ok","loaded":{"by":"агент","at":"2026-01-01T12:00:00Z"}}`
)

// Карта без правок — без последней правки, карта с правками — с ней и числом неразобранных.
func TestListMaps_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	atlas := exchange.MapCard{Summary: exchange.MapSummary{
		Slug: "atlas", Name: "Атлас", Status: "stable", Folder: exchange.Folder{Access: "read-only", ReadOnlyReason: "чужая карта", Sync: "missing"},
	}}
	edited := exchange.MapCard{Summary: clinic, Last: &exchange.Edit{At: "2026-11-29T15:10:00+03:00", By: "агент"}, Pending: 2}
	uc.EXPECT().ListMaps(mock.Anything, "p1", paging.Page{Number: 2, Size: 2}).Return([]exchange.MapCard{atlas, edited}, 5, nil).Once()

	resp := setup(t, uc).GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps?page=2&size=2")

	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.JSONEq(t, `{"data":[{"map":"atlas","ref":"xpm:map:atlas","name":"Атлас","status":"stable","version":0,`+
		`"folder":{"access":"read-only","read_only_reason":"чужая карта","sync":"missing"},"pending_count":0},`+clinicJS+`,`+
		`"last_change":{"at":"2026-11-29T15:10:00+03:00","by":"агент"},"pending_count":2}],`+
		`"total":5,"page":2,"size":2}`, resp.Body.String())
}

func TestGetMap_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().GetMap(mock.Anything, "p1", "clinic").Return(&exchange.MapView{
		Summary: clinic, Source: []byte("xpm: 4\n"), Tree: map[string]any{"xpm": 4, "map": map[string]any{"name": "Запись к врачу"}},
		Order:   exchange.Order{Stages: []string{"appeal"}, Channels: []string{"web"}, Nodes: []string{"1"}, Zones: []string{}, Corridors: []string{}},
		Pending: []exchange.Change{{N: 4, At: "2026-11-29T15:10:00+03:00", By: "агент", Action: "rename", State: "допущение", Refs: []string{"xpm:point:clinic/1"}}},
		Locked:  []string{"xpm:point:clinic/1"},
	}, nil).Once()

	resp := setup(t, uc).GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic")

	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.JSONEq(t, `{"data":`+clinicJS+`,"source":"xpm: 4\n","content":{"xpm":4,"map":{"name":"Запись к врачу"}},`+
		`"order":{"stages":["appeal"],"channels":["web"],"nodes":["1"],"zones":[],"corridors":[]},`+
		`"pending":[{"n":4,"at":"2026-11-29T15:10:00+03:00","by":"агент","action":"rename","state":"допущение","refs":["xpm:point:clinic/1"]}],`+
		`"locked":["xpm:point:clinic/1"]}}`, resp.Body.String())
}

func TestReadMaps_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"no project", exchange.ErrNotFound, http.StatusNotFound, "EXCHANGE_PROJECT_NOT_FOUND"},
		{"no map", exchange.ErrMapNotFound, http.StatusNotFound, "EXCHANGE_MAP_NOT_FOUND"},
		{"forbidden", &policy.ForbiddenError{Reason: "admin only"}, http.StatusForbidden, "FORBIDDEN"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc := mocks.NewMockUsecase(t)
			uc.EXPECT().ListMaps(mock.Anything, "p1", paging.Page{Number: 1, Size: 20}).Return(nil, 0, tc.err).Once()
			uc.EXPECT().GetMap(mock.Anything, "p1", "clinic").Return(nil, tc.err).Once()

			api := setup(t, uc)
			handlertest.AssertAPIError(t, api.GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps"), tc.status, tc.code)
			handlertest.AssertAPIError(t, api.GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic"), tc.status, tc.code)
		})
	}
}

// Папку карты не по образцу схема отвергает до usecase.
func TestGetMap_SchemaRefusesSlug(t *testing.T) {
	t.Parallel()
	resp := setup(t, mocks.NewMockUsecase(t)).GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/Clinic")

	handlertest.AssertStatus(t, resp, http.StatusUnprocessableEntity)
}
