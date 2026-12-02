package http_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	exchangehttp "git.stit.tech/stit-core-app/backend/internal/domain/exchange/delivery/http"
	"git.stit.tech/stit-core-app/backend/internal/domain/exchange/delivery/http/mocks"
	"git.stit.tech/stit-core-app/backend/internal/platform/authgate"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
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
