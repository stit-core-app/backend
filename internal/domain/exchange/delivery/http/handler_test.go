package http_test

import (
	"encoding/json"
	"net/http"
	"strings"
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
	at        = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	writtenAt = at.Add(time.Hour)
	clinic    = exchange.MapSummary{Slug: "clinic", Name: "Запись к врачу", Status: "draft", Version: 4, Folder: exchange.Folder{
		Access: "editable", Sync: "ok", Loaded: &exchange.Stamp{By: "агент", At: at}, WrittenAt: &writtenAt, FilesWrite: "open",
	}}
	clinicJS = `{"map":"clinic","ref":"xpm:map:clinic","name":"Запись к врачу","status":"draft","version":4,"default":false,` +
		`"folder":{"access":"editable","sync":"ok","loaded":{"by":"агент","at":"2026-01-01T12:00:00Z"},` +
		`"written_at":"2026-01-01T13:00:00Z","files_write":"open"}`
)

// Карта без правок — без последней правки, карта с правками — с ней и числом неразобранных; цель из паспорта — когда
// она есть; запись в папку карты — у каждой своя.
func TestListMaps_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	atlas := exchange.MapCard{Summary: exchange.MapSummary{
		Slug: "atlas", Name: "Атлас", Status: "stable",
		Folder: exchange.Folder{Access: "read-only", ReadOnlyReason: "чужая карта", Sync: "missing", FilesWrite: "closed"},
	}}
	edited := exchange.MapCard{
		Summary: clinic, Modality: "как есть", Purpose: "Найти, где теряется запись",
		Last: &exchange.Edit{At: "2026-11-29T15:10:00+03:00", By: "агент"}, Pending: 2,
	}
	uc.EXPECT().ListMaps(mock.Anything, "p1", paging.Page{Number: 2, Size: 2}).Return([]exchange.MapCard{atlas, edited}, 5, nil).Once()

	resp := setup(t, uc).GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps?page=2&size=2")

	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.JSONEq(t, `{"data":[{"map":"atlas","ref":"xpm:map:atlas","name":"Атлас","status":"stable","version":0,"default":false,`+
		`"folder":{"access":"read-only","read_only_reason":"чужая карта","sync":"missing","files_write":"closed"},`+
		`"modality":"","pending_count":0},`+
		clinicJS+`,"modality":"как есть","purpose":"Найти, где теряется запись",`+
		`"last_change":{"at":"2026-11-29T15:10:00+03:00","by":"агент"},"pending_count":2}],`+
		`"total":5,"page":2,"size":2}`, resp.Body.String())
}

// Карта по умолчанию в перечне встроенного проекта — с отметкой.
func TestListMaps_Default(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	guide := exchange.MapCard{
		Summary: exchange.MapSummary{
			Slug: "kak-rabotat", Name: "Как работать со stit-core", Status: "draft", Default: true,
			Folder: exchange.Folder{Access: "editable", Sync: "ok", FilesWrite: "unavailable"},
		},
		Modality: "гибрид",
	}
	uc.EXPECT().ListMaps(mock.Anything, "b1", paging.Page{Number: 1, Size: 20}).Return([]exchange.MapCard{guide}, 1, nil).Once()

	resp := setup(t, uc).GetCtx(identitytest.Admin("a1"), "/api/projects/b1/maps")

	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.JSONEq(t, `{"data":[{"map":"kak-rabotat","ref":"xpm:map:kak-rabotat","name":"Как работать со stit-core",`+
		`"status":"draft","version":0,"default":true,"folder":{"access":"editable","sync":"ok","files_write":"unavailable"},`+
		`"modality":"гибрид","pending_count":0}],"total":1,"page":1,"size":20}`, resp.Body.String())
}

func TestGetMap_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	changed := time.Date(2026, 12, 3, 5, 0, 0, 500000000, time.UTC)
	uc.EXPECT().GetMap(mock.Anything, "p1", "clinic").Return(&exchange.MapView{
		Summary: clinic, Source: []byte("xpm: 4\n"), Tree: map[string]any{"xpm": 4, "map": map[string]any{"name": "Запись к врачу"}, "nodes": []any{
			map[string]any{"id": "Т1", "table": map[string]any{"rows": []any{map[string]any{"cells": []any{"да"}, "to": "1", "label": "Да"}}}},
		}},
		Order: exchange.Order{Stages: []string{"appeal"}, Channels: []string{"web"}, Nodes: []string{"1"}, Zones: []string{}, Corridors: []string{}},
		Pending: []exchange.Change{{
			N: 4, At: "2026-11-29T15:10:00+03:00", By: "Врач", Action: "rename", State: "столкновение", Refs: []string{"xpm:point:clinic/1"},
			Items: []exchange.PlacedItem{{
				ChangeItem: exchange.ChangeItem{Ref: "xpm:point:clinic/1", Field: "name", Op: "изменение", Before: json.RawMessage(`"Хочу"`), After: json.RawMessage(`"Записаться"`)},
				Current:    json.RawMessage(`"Записаться к врачу"`), Behind: &exchange.ChangeStamp{N: 3, By: "Аналитик", At: "2026-11-29T15:00:00+03:00"},
			}},
		}},
		Locked:   []string{"xpm:point:clinic/1"},
		Comments: exchange.CommentsHead{Open: 2, ChangedAt: &changed},
	}, nil).Once()

	resp := setup(t, uc).GetCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic")

	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.JSONEq(t, `{"data":`+clinicJS+`,"source":"xpm: 4\n","content":{"xpm":4,"map":{"name":"Запись к врачу"},`+
		`"nodes":[{"id":"Т1","table":{"rows":[{"cells":["да"],"to":"1","label":"Да"}]}}]},`+
		`"order":{"stages":["appeal"],"channels":["web"],"nodes":["1"],"zones":[],"corridors":[]},`+
		`"pending":[{"n":4,"at":"2026-11-29T15:10:00+03:00","by":"Врач","action":"rename","state":"столкновение","refs":["xpm:point:clinic/1"],`+
		`"items":[{"ref":"xpm:point:clinic/1","field":"name","op":"изменение","before":"Хочу","after":"Записаться","current":"Записаться к врачу",`+
		`"change":{"n":3,"by":"Аналитик","at":"2026-11-29T15:00:00+03:00"}}]}],`+
		`"locked":["xpm:point:clinic/1"],"comments":{"open":2,"changed_at":"2026-12-03T05:00:00.5Z"}}}`, resp.Body.String())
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

const editBody = `{"action":"add","target":{"ref":"xpm:point:clinic"},"value":{"lane":"patient","name":"Звонок"},` +
	`"expected_version":4,"seen_load":"2026-12-01T09:30:00.123456Z","request_id":"0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0b"}`

// Правка: тело — вход usecase как есть, значение — байты запроса; ответ — номер, версия, статус человека null и элементы.
func TestEditMap_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	seen := time.Date(2026, 12, 1, 9, 30, 0, 123456000, time.UTC)
	uc.EXPECT().EditMap(mock.Anything, exchange.EditMapInput{
		ProjectID: "p1", Slug: "clinic", Action: "add", Ref: "xpm:point:clinic", Value: json.RawMessage(`{"lane":"patient","name":"Звонок"}`),
		Expected: 4, Seen: &seen, RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0b",
	}).Return(&exchange.EditMapOutput{N: 5, Version: 7, Items: []exchange.PlacedItem{
		{
			ChangeItem: exchange.ChangeItem{Ref: "xpm:lane:clinic/lab", Op: "перестановка", Before: json.RawMessage(`"doctor"`), After: json.RawMessage(`null`)},
			Current:    json.RawMessage(`null`), Behind: &exchange.ChangeStamp{N: 5, By: "Аналитик", At: "2026-12-01T09:31:00Z"},
		},
		{ChangeItem: exchange.ChangeItem{Ref: "xpm:point:clinic/18", Field: "note", Op: "удаление", Before: json.RawMessage(`"со слов"`)}},
	}}, nil).Once()

	resp := setup(t, uc).PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/changes", strings.NewReader(editBody))

	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.JSONEq(t, `{"data":{"n":5,"version":7,"state":null,"items":[`+
		`{"ref":"xpm:lane:clinic/lab","op":"перестановка","before":"doctor","after":null,"current":null,`+
		`"change":{"n":5,"by":"Аналитик","at":"2026-12-01T09:31:00Z"}},`+
		`{"ref":"xpm:point:clinic/18","field":"note","op":"удаление","before":"со слов"}]}}`, resp.Body.String())
}

// Карта без загрузки — seen_load null, правка без значения — без value; статус правки — строкой.
func TestEditMap_NoLoadNoValue(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().EditMap(mock.Anything, exchange.EditMapInput{
		ProjectID: "p1", Slug: "clinic", Action: "remove", Ref: "xpm:point:clinic/18", Field: "note",
		RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0b",
	}).Return(&exchange.EditMapOutput{N: 1, Version: 1, State: "допущение", Items: []exchange.PlacedItem{}}, nil).Once()
	body := `{"action":"remove","target":{"ref":"xpm:point:clinic/18","field":"note"},"expected_version":0,"seen_load":null,` +
		`"request_id":"0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0b"}`

	resp := setup(t, uc).PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/changes", strings.NewReader(body))

	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.JSONEq(t, `{"data":{"n":1,"version":1,"state":"допущение","items":[]}}`, resp.Body.String())
}

// Отказы правки — коды контракта со статусами.
func TestEditMap_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{exchange.ErrAgentEditsDisabled, http.StatusForbidden, "EXCHANGE_AGENT_EDITS_DISABLED"},
		{exchange.ErrInvalidRequestID, http.StatusUnprocessableEntity, "EXCHANGE_INVALID_REQUEST_ID"},
		{exchange.ErrRequestReused, http.StatusUnprocessableEntity, "EXCHANGE_REQUEST_ID_REUSED"},
		{exchange.ErrElementNotFound, http.StatusNotFound, "EXCHANGE_ELEMENT_NOT_FOUND"},
		{exchange.ErrVersionAhead, http.StatusConflict, "EXCHANGE_VERSION_AHEAD"},
		{exchange.ErrElementLocked, http.StatusConflict, "EXCHANGE_ELEMENT_LOCKED"},
		{exchange.ErrReadOnly, http.StatusConflict, "EXCHANGE_MAP_READ_ONLY"},
		{exchange.ErrFilesDiverged, http.StatusConflict, "EXCHANGE_MAP_FILES_CHANGED"},
		{exchange.ErrStaleView, http.StatusConflict, "EXCHANGE_MAP_VIEW_STALE"},
		{exchange.ErrMapStable, http.StatusConflict, "EXCHANGE_MAP_STABLE"},
		{exchange.ErrIDTaken, http.StatusConflict, "EXCHANGE_ID_TAKEN"},
		{exchange.ErrElementChanged, http.StatusConflict, "EXCHANGE_ELEMENT_CHANGED"},
		{exchange.ErrUndoUnavailable, http.StatusConflict, "EXCHANGE_UNDO_UNAVAILABLE"},
		{exchange.ErrNoSignature, http.StatusConflict, "EXCHANGE_NO_SIGNATURE"},
		{exchange.ErrInvalidEdit, http.StatusUnprocessableEntity, "EXCHANGE_CHANGE_INVALID"},
		{exchange.ErrNothingChanged, http.StatusUnprocessableEntity, "EXCHANGE_NOTHING_CHANGED"},
		{exchange.ErrBrokenReference, http.StatusUnprocessableEntity, "EXCHANGE_REFERENCE_BROKEN"},
		{exchange.ErrLinkExists, http.StatusUnprocessableEntity, "EXCHANGE_LINK_EXISTS"},
		{exchange.ErrInvalidResult, http.StatusUnprocessableEntity, "EXCHANGE_INVALID_RESULT"},
		{exchange.ErrEditCheckFailed, http.StatusUnprocessableEntity, "EXCHANGE_EDIT_CHECK_FAILED"},
		{exchange.ErrLayerUtilityFailed, http.StatusBadGateway, "EXCHANGE_LAYER_UTILITY_FAILED"},
	}
	for _, tc := range tests {
		t.Run(tc.code, func(t *testing.T) {
			t.Parallel()
			uc := mocks.NewMockUsecase(t)
			uc.EXPECT().EditMap(mock.Anything, mock.Anything).Return(nil, tc.err).Once()

			resp := setup(t, uc).PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/changes", strings.NewReader(editBody))

			handlertest.AssertAPIError(t, resp, tc.status, tc.code)
		})
	}
}

// Тело не по схеме — 422 до usecase: действия нет в словаре, ключ запроса не UUID, нет отметки загрузки или адреса.
func TestEditMap_SchemaRefuses(t *testing.T) {
	t.Parallel()
	for _, body := range []string{
		strings.Replace(editBody, `"add"`, `"rename"`, 1),
		strings.Replace(editBody, `"0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0b"`, `"r1"`, 1),
		strings.Replace(editBody, `"seen_load":"2026-12-01T09:30:00.123456Z",`, ``, 1),
		strings.Replace(editBody, `"target":{"ref":"xpm:point:clinic"},`, ``, 1),
		strings.Replace(editBody, `"expected_version":4`, `"expected_version":-1`, 1),
	} {
		resp := setup(t, mocks.NewMockUsecase(t)).PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/changes", strings.NewReader(body))

		handlertest.AssertStatus(t, resp, http.StatusUnprocessableEntity)
	}
}

const decideBody = `{"decision":"confirm","seen_load":"2026-12-01T09:30:00.123456Z","request_id":"0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0c"}`

// Разбор: номер из пути и тело — вход usecase как есть; ответ — правка разбора с местами на карте и разобранное
// столкновение.
func TestDecideMapChange_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	seen := time.Date(2026, 12, 1, 9, 30, 0, 123456000, time.UTC)
	uc.EXPECT().DecideMapChange(mock.Anything, exchange.DecideMapInput{
		ProjectID: "p1", Slug: "clinic", N: 3, Decision: "confirm", Seen: &seen, RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0c",
	}).Return(&exchange.DecideMapOutput{Change: exchange.EditMapOutput{N: 4, Version: 4, Items: []exchange.PlacedItem{{
		ChangeItem: exchange.ChangeItem{Ref: "xpm:point:clinic/1", Field: "name", Op: "изменение", Before: json.RawMessage(`"Записаться"`), After: json.RawMessage(`"Записаться к врачу"`)},
		Current:    json.RawMessage(`"Записаться к врачу"`), Behind: &exchange.ChangeStamp{N: 4, By: "Аналитик", At: "2026-12-01T09:31:00Z"},
	}}}, Decided: 3, State: "подтверждено"}, nil).Once()

	resp := setup(t, uc).PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/changes/3/decision", strings.NewReader(decideBody))

	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.JSONEq(t, `{"data":{"n":4,"version":4,"state":null,"items":[{"ref":"xpm:point:clinic/1","field":"name","op":"изменение",`+
		`"before":"Записаться","after":"Записаться к врачу","current":"Записаться к врачу","change":{"n":4,"by":"Аналитик","at":"2026-12-01T09:31:00Z"}}],`+
		`"decided":{"n":3,"state":"подтверждено"}}}`, resp.Body.String())
}

// Отказы разбора — коды контракта со статусами.
func TestDecideMapChange_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{exchange.ErrAgentCannotDecide, http.StatusForbidden, "EXCHANGE_AGENT_CANNOT_DECIDE"},
		{exchange.ErrChangeNotFound, http.StatusNotFound, "EXCHANGE_CHANGE_NOT_FOUND"},
		{exchange.ErrChangeDecided, http.StatusConflict, "EXCHANGE_CHANGE_DECIDED"},
		{exchange.ErrChangeNotPending, http.StatusConflict, "EXCHANGE_CHANGE_NOT_PENDING"},
		{exchange.ErrElementLocked, http.StatusConflict, "EXCHANGE_ELEMENT_LOCKED"},
		{exchange.ErrRequestReused, http.StatusUnprocessableEntity, "EXCHANGE_REQUEST_ID_REUSED"},
		{exchange.ErrStaleView, http.StatusConflict, "EXCHANGE_MAP_VIEW_STALE"},
		{exchange.ErrEditCheckFailed, http.StatusUnprocessableEntity, "EXCHANGE_EDIT_CHECK_FAILED"},
	}
	for _, tc := range tests {
		t.Run(tc.code, func(t *testing.T) {
			t.Parallel()
			uc := mocks.NewMockUsecase(t)
			uc.EXPECT().DecideMapChange(mock.Anything, mock.Anything).Return(nil, tc.err).Once()

			resp := setup(t, uc).PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/changes/3/decision", strings.NewReader(decideBody))

			handlertest.AssertAPIError(t, resp, tc.status, tc.code)
		})
	}
}

// Тело или путь не по схеме — 422 до usecase: решения нет в словаре, ключ запроса не UUID, нет отметки загрузки,
// номер не больше нуля.
func TestDecideMapChange_SchemaRefuses(t *testing.T) {
	t.Parallel()
	tests := []struct{ path, body string }{
		{"/api/projects/p1/maps/clinic/changes/3/decision", strings.Replace(decideBody, `"confirm"`, `"undo"`, 1)},
		{"/api/projects/p1/maps/clinic/changes/3/decision", strings.Replace(decideBody, `"0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0c"`, `"r1"`, 1)},
		{"/api/projects/p1/maps/clinic/changes/3/decision", strings.Replace(decideBody, `"seen_load":"2026-12-01T09:30:00.123456Z",`, ``, 1)},
		{"/api/projects/p1/maps/clinic/changes/0/decision", decideBody},
	}
	for _, tc := range tests {
		resp := setup(t, mocks.NewMockUsecase(t)).PostCtx(identitytest.Admin("a1"), tc.path, strings.NewReader(tc.body))

		handlertest.AssertStatus(t, resp, http.StatusUnprocessableEntity)
	}
}

// Показ и подтверждение перезаписи: mode — флаг подтверждения, seen_files — отпечатки показа; ответ — файлы папки и
// что с ними станет, первым — чьё содержимое пропадёт; ошибки — таблицей операции.
func TestOverwriteMapFiles_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	report := &exchange.OverwriteReport{Replaced: []string{"docs/xpm/clinic/map.yaml"}, Files: []exchange.OverwriteFile{
		{Fingerprint: exchange.Fingerprint{Name: "docs/xpm/clinic/map.yaml", SHA256: "aa"}, State: exchange.FileReplace},
		{Fingerprint: exchange.Fingerprint{Name: "docs/xpm/clinic/map.changes.yaml"}, State: exchange.FileKeep},
	}}
	uc.EXPECT().OverwriteMapFiles(mock.Anything, exchange.OverwriteMapFilesInput{
		ProjectID: "p1", Slug: "clinic", Seen: []exchange.Fingerprint{},
	}).Return(report, nil).Once()
	uc.EXPECT().OverwriteMapFiles(mock.Anything, exchange.OverwriteMapFilesInput{
		ProjectID: "p1", Slug: "clinic", Confirm: true, Seen: []exchange.Fingerprint{{Name: "docs/xpm/clinic/map.yaml", SHA256: "aa"}},
	}).Return(&exchange.OverwriteReport{Replaced: report.Replaced, Files: report.Files, Written: true}, nil).Once()
	uc.EXPECT().OverwriteMapFiles(mock.Anything, mock.Anything).Return(nil, exchange.ErrPreviewStale).Once()
	api := setup(t, uc)

	preview := api.PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/overwrite", strings.NewReader(`{"mode":"preview"}`))
	confirm := api.PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/overwrite",
		strings.NewReader(`{"mode":"confirm","seen_files":[{"name":"docs/xpm/clinic/map.yaml","sha256":"aa"}]}`))
	stale := api.PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/overwrite", strings.NewReader(`{"mode":"confirm"}`))

	handlertest.AssertStatus(t, preview, http.StatusOK)
	files := `"files":[{"name":"docs/xpm/clinic/map.yaml","sha256":"aa","state":"replace"},` +
		`{"name":"docs/xpm/clinic/map.changes.yaml","sha256":"","state":"keep"}]`
	require.JSONEq(t, `{"data":{"replaced":["docs/xpm/clinic/map.yaml"],`+files+`,"written":false}}`, preview.Body.String())
	handlertest.AssertStatus(t, confirm, http.StatusOK)
	require.JSONEq(t, `{"data":{"replaced":["docs/xpm/clinic/map.yaml"],`+files+`,"written":true}}`, confirm.Body.String())
	handlertest.AssertStatus(t, stale, http.StatusConflict)
	require.Contains(t, stale.Body.String(), "EXCHANGE_OVERWRITE_PREVIEW_STALE")
}

// Показ и подтверждение загрузки: вход usecase — режим и отпечатки показа, ответ — план целиком; устаревший показ —
// 409 со своим кодом.
func TestLoadMapFolder_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	renamed := exchange.ChangeItem{Ref: "xpm:point:clinic/5", Field: "name", Op: "изменение", Before: json.RawMessage(`"a"`), After: json.RawMessage(`"b"`)}
	files := []exchange.Fingerprint{{Name: "docs/xpm/clinic/map.yaml", SHA256: "aa"}}
	uc.EXPECT().LoadMapFolder(mock.Anything, exchange.LoadMapFolderInput{ProjectID: "p1", Slug: "clinic", Seen: []exchange.Fingerprint{}}).
		Return(&exchange.LoadPlanReport{
			Case: exchange.PlanLoad, Files: files, Losses: []exchange.ChangeItem{{Ref: "xpm:point:clinic/7", Op: "удаление", Before: json.RawMessage(`{"id":"7"}`)}},
			New: []int{2}, ChangedInside: []int{1}, Transfer: []exchange.ChangeItem{renamed},
			Stop:       &exchange.LoadStop{Kind: exchange.StopElement, Ref: renamed.Ref, Field: "name", Journal: renamed.Before, File: renamed.After},
			Divergence: &exchange.Divergence{FirstOwn: 2, Theirs: []int{2}},
			Findings:   []exchange.Finding{{Code: "XPM-W01", Severity: "warning", Message: "нет этапов", File: "docs/xpm/clinic/map.yaml"}},
		}, nil).Once()
	uc.EXPECT().LoadMapFolder(mock.Anything, exchange.LoadMapFolderInput{ProjectID: "p1", Slug: "clinic", Confirm: true, Seen: files}).
		Return(&exchange.LoadPlanReport{
			Case: exchange.PlanEither, Files: files, Losses: []exchange.ChangeItem{}, New: []int{}, ChangedInside: []int{}, Transfer: []exchange.ChangeItem{},
			Findings: []exchange.Finding{}, Loaded: &exchange.Stamp{By: "Аналитик", At: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)},
		}, nil).Once()
	uc.EXPECT().LoadMapFolder(mock.Anything, mock.Anything).Return(nil, exchange.ErrLoadPreviewStale).Once()
	api := setup(t, uc)

	preview := api.PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/load", strings.NewReader(`{"mode":"preview"}`))
	confirm := api.PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/load",
		strings.NewReader(`{"mode":"confirm","seen_files":[{"name":"docs/xpm/clinic/map.yaml","sha256":"aa"}]}`))
	stale := api.PostCtx(identitytest.Admin("a1"), "/api/projects/p1/maps/clinic/load", strings.NewReader(`{"mode":"confirm"}`))

	handlertest.AssertStatus(t, preview, http.StatusOK)
	require.JSONEq(t, `{"data":{"case":"load","files":[{"name":"docs/xpm/clinic/map.yaml","sha256":"aa"}],`+
		`"losses":[{"ref":"xpm:point:clinic/7","op":"удаление","before":{"id":"7"}}],"new":[2],"changed_inside":[1],`+
		`"transfer":[{"ref":"xpm:point:clinic/5","field":"name","op":"изменение","before":"a","after":"b"}],`+
		`"stop":{"kind":"element","ref":"xpm:point:clinic/5","field":"name","journal":"a","file":"b"},"divergence":{"first_own":2,"theirs":[2]},`+
		`"findings":[{"code":"XPM-W01","severity":"warning","message":"нет этапов","file":"docs/xpm/clinic/map.yaml"}]}}`, preview.Body.String())
	handlertest.AssertStatus(t, confirm, http.StatusOK)
	require.JSONEq(t, `{"data":{"case":"load-or-overwrite","files":[{"name":"docs/xpm/clinic/map.yaml","sha256":"aa"}],"losses":[],"new":[],`+
		`"changed_inside":[],"transfer":[],"findings":[],"loaded":{"by":"Аналитик","at":"2026-12-02T10:00:00Z"}}}`, confirm.Body.String())
	handlertest.AssertStatus(t, stale, http.StatusConflict)
	require.Contains(t, stale.Body.String(), "EXCHANGE_LOAD_PREVIEW_STALE")
}
