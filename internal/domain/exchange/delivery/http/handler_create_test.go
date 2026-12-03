package http_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/exchange/delivery/http/mocks"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core/golibinfra/testkit/handlertest"
)

const createBody = `{"name":"Запись к врачу","modality":"как есть","purpose":"Найти потери",` +
	`"boundary":{"start":"Звонок","end":"Приём"},"context":"Клиника","pair":"zapis-k-vrachu-kak-budet","actor":"Пациент",` +
	`"request_id":"0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0b"}`

// Новая карта: поля окна и граница — во вход usecase как есть, ответ — карточка карты, как в listMaps.
func TestCreateMap_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().CreateMap(mock.Anything, exchange.CreateMapInput{
		ProjectID: "p1", Name: "Запись к врачу", Modality: "как есть", Actor: "Пациент", Purpose: "Найти потери",
		Start: "Звонок", End: "Приём", Context: "Клиника", Pair: "zapis-k-vrachu-kak-budet",
		RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0b",
	}).Return(&exchange.MapCard{
		Summary: clinic, Modality: "как есть", Purpose: "Найти потери",
		Last: &exchange.Edit{At: "2026-11-29T15:10:00+03:00", By: "Аналитик"},
	}, nil).Once()

	resp := setup(t, uc).PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps", strings.NewReader(createBody))

	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.JSONEq(t, `{"data":`+clinicJS+`,"modality":"как есть","purpose":"Найти потери",`+
		`"last_change":{"at":"2026-11-29T15:10:00+03:00","by":"Аналитик"},"pending_count":0}}`, resp.Body.String())
}

// Окно без необязательных полей: границы, цели, контекста, пары и актора нет — во входе usecase пусто.
func TestCreateMap_Bare(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().CreateMap(mock.Anything, exchange.CreateMapInput{
		ProjectID: "p1", Name: "Запись к врачу", Modality: "гибрид", RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0b",
	}).Return(&exchange.MapCard{Summary: clinic, Modality: "гибрид"}, nil).Once()
	body := `{"name":"Запись к врачу","modality":"гибрид","request_id":"0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0b"}`

	resp := setup(t, uc).PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps", strings.NewReader(body))

	handlertest.AssertStatus(t, resp, http.StatusOK)
}

// Отказы новой карты — коды контракта со статусами; карта не по схеме и ключ запроса — с полем.
func TestCreateMap_Errors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err    error
		status int
		code   string
		field  string
	}{
		{exchange.ErrInvalidMap, http.StatusUnprocessableEntity, "EXCHANGE_INVALID_MAP", "body.name"},
		{exchange.ErrProjectArchived, http.StatusConflict, "EXCHANGE_PROJECT_ARCHIVED", ""},
		{exchange.ErrRequestReused, http.StatusUnprocessableEntity, "EXCHANGE_REQUEST_ID_REUSED", "body.request_id"},
		{exchange.ErrNoSignature, http.StatusConflict, "EXCHANGE_NO_SIGNATURE", ""},
		{exchange.ErrAgentEditsDisabled, http.StatusForbidden, "EXCHANGE_AGENT_EDITS_DISABLED", ""},
		{exchange.ErrEditCheckFailed, http.StatusUnprocessableEntity, "EXCHANGE_EDIT_CHECK_FAILED", ""},
		{exchange.ErrStrategyUnavailable, http.StatusServiceUnavailable, "EXCHANGE_STRATEGY_UNAVAILABLE", ""},
		{exchange.ErrNotFound, http.StatusNotFound, "EXCHANGE_PROJECT_NOT_FOUND", ""},
	} {
		t.Run(tc.code, func(t *testing.T) {
			t.Parallel()
			uc := mocks.NewMockUsecase(t)
			uc.EXPECT().CreateMap(mock.Anything, mock.Anything).Return(nil, tc.err).Once()

			resp := setup(t, uc).PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps", strings.NewReader(createBody))

			handlertest.AssertAPIError(t, resp, tc.status, tc.code)
			errs := handlertest.DecodeAPIError(t, resp).Errors
			if tc.field == "" {
				require.Empty(t, errs)
				return
			}
			require.Len(t, errs, 1)
			require.Equal(t, tc.field, errs[0].Location)
		})
	}
}

// Тело не по схеме — 422 до usecase: нет названия или оно пустое, модальности нет в словаре, пара — не адрес карты,
// ключ запроса не UUID.
func TestCreateMap_SchemaRefuses(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		body string
	}{
		{"no name", strings.Replace(createBody, `"name":"Запись к врачу",`, ``, 1)},
		{"empty name", strings.Replace(createBody, `"name":"Запись к врачу"`, `"name":""`, 1)},
		{"modality", strings.Replace(createBody, `"как есть"`, `"как было"`, 1)},
		{"pair", strings.Replace(createBody, `"zapis-k-vrachu-kak-budet"`, `"Запись"`, 1)},
		{"request id", strings.Replace(createBody, `"0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0b"`, `"r1"`, 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resp := setup(t, mocks.NewMockUsecase(t)).PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps", strings.NewReader(tc.body))

			handlertest.AssertStatus(t, resp, http.StatusUnprocessableEntity)
		})
	}
}
