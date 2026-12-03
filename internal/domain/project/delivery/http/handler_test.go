package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	projecthttp "git.stit.tech/stit-core-app/backend/internal/domain/project/delivery/http"
	"git.stit.tech/stit-core-app/backend/internal/domain/project/delivery/http/mocks"
	"git.stit.tech/stit-core-app/backend/internal/platform/authgate"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/testkit/handlertest"
)

func setup(t *testing.T, uc *mocks.MockUsecase) handlertest.API {
	t.Helper()
	return handlertest.NewAPI(t, func(api huma.API) {
		projecthttp.Register(api, projecthttp.NewHandler(uc))
	}, handlertest.WithSecuritySchemes(authgate.CookieScheme(identitytest.Extract)))
}

var (
	at        = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	connected = &project.ProjectCard{
		Project: &project.Project{
			ID: "id-1", Org: "acme", Name: "Акме", Strategy: "/projects/acme", State: project.StateActive,
			Origin: project.OriginConnected, Version: 2, CreatedAt: at, UpdatedAt: at.Add(time.Hour),
		},
		Description: "Запись пациентов", Maps: 3, Pending: 2, LastChangeAt: "2026-12-02T10:00:00+03:00",
	}
	// bare — карточка без описания и правок: этих полей в ответе нет, карты и правки — нулями.
	bare = project.ProjectCard{Project: &project.Project{
		ID: "id-2", Org: "beta", Name: "Бета", Strategy: "/projects/beta", State: project.StateActive,
		Origin: project.OriginConnected, Version: 1, CreatedAt: at, UpdatedAt: at,
	}}
	connectBody = `{"org":"acme","name":"Акме","strategy":"/projects/acme","description":"Запись пациентов"}`
	connectIn   = project.ConnectProjectInput{Org: "acme", Name: "Акме", Strategy: "/projects/acme", Description: "Запись пациентов"}
)

type change struct {
	At string `json:"at"`
}

type view struct {
	ID          string    `json:"id"`
	Org         string    `json:"org"`
	Name        string    `json:"name"`
	Strategy    string    `json:"strategy"`
	State       string    `json:"state"`
	Origin      string    `json:"origin"`
	Version     int       `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Description *string   `json:"description"`
	Maps        int       `json:"maps"`
	Pending     int       `json:"pending"`
	LastChange  *change   `json:"last_change"`
}

var (
	described     = "Запись пациентов"
	connectedView = view{
		ID: "id-1", Org: "acme", Name: "Акме", Strategy: "/projects/acme", State: "active", Origin: "connected", Version: 2,
		CreatedAt: at, UpdatedAt: at.Add(time.Hour), Description: &described, Maps: 3, Pending: 2,
		LastChange: &change{At: "2026-12-02T10:00:00+03:00"},
	}
	bareView = view{
		ID: "id-2", Org: "beta", Name: "Бета", Strategy: "/projects/beta", State: "active", Origin: "connected", Version: 1,
		CreatedAt: at, UpdatedAt: at,
	}
)

func TestConnectProject_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().ConnectProject(mock.Anything, connectIn).Return(connected, nil).Once()

	resp := setup(t, uc).PostCtx(identitytest.Admin("a1"), "/api/projects", strings.NewReader(connectBody))

	handlertest.AssertStatus(t, resp, http.StatusOK)
	var body struct {
		Data view `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
	require.Equal(t, connectedView, body.Data)
}

func TestConnectProject_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		ctx    context.Context
		err    error
		status int
		code   string
		field  string // "" — ошибка не поля
	}{
		{"invalid org", identitytest.Admin("a1"), project.ErrInvalidOrg, http.StatusUnprocessableEntity, "PROJECT_INVALID_ORG", "body.org"},
		{"invalid name", identitytest.Admin("a1"), project.ErrInvalidName, http.StatusUnprocessableEntity, "PROJECT_INVALID_NAME", "body.name"},
		{"invalid description", identitytest.Admin("a1"), project.ErrInvalidDescription, http.StatusUnprocessableEntity, "PROJECT_INVALID_DESCRIPTION", "body.description"},
		{"invalid path", identitytest.Admin("a1"), project.ErrInvalidStrategy, http.StatusUnprocessableEntity, "PROJECT_INVALID_STRATEGY", "body.strategy"},
		{"outside", identitytest.Admin("a1"), project.ErrOutsideProjects, http.StatusUnprocessableEntity, "PROJECT_STRATEGY_NOT_FOUND", "body.strategy"},
		{"no fork", identitytest.Admin("a1"), project.ErrStrategyNotFound, http.StatusUnprocessableEntity, "PROJECT_STRATEGY_NOT_FOUND", "body.strategy"},
		{"format", identitytest.Admin("a1"), project.ErrFormatVersionMismatch, http.StatusUnprocessableEntity, "PROJECT_FORMAT_VERSION_MISMATCH", ""},
		{"unavailable", identitytest.Admin("a1"), project.ErrStrategyUnavailable, http.StatusServiceUnavailable, "PROJECT_STRATEGY_UNAVAILABLE", ""},
		{"taken", identitytest.Admin("a1"), project.ErrStrategyTaken, http.StatusConflict, "PROJECT_STRATEGY_TAKEN", ""},
		{"concurrent", identitytest.Admin("a1"), project.ErrConcurrentUpdate, http.StatusConflict, "PROJECT_CONCURRENT_UPDATE", ""},
		{"built-in", identitytest.Admin("a1"), project.ErrBuiltInProject, http.StatusConflict, "PROJECT_BUILTIN", ""},
		{"forbidden", identitytest.Client("u1"), &policy.ForbiddenError{Reason: "admin only"}, http.StatusForbidden, "FORBIDDEN", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc := mocks.NewMockUsecase(t)
			uc.EXPECT().ConnectProject(mock.Anything, connectIn).Return(nil, tc.err).Once()

			resp := setup(t, uc).PostCtx(tc.ctx, "/api/projects", strings.NewReader(connectBody))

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

// Организацию не по образцу схема отвергает до usecase.
func TestConnectProject_SchemaRefusesOrg(t *testing.T) {
	t.Parallel()
	resp := setup(t, mocks.NewMockUsecase(t)).PostCtx(identitytest.Admin("a1"), "/api/projects",
		strings.NewReader(`{"org":"Acme","name":"Акме","strategy":"/projects/acme"}`))

	handlertest.AssertStatus(t, resp, http.StatusUnprocessableEntity)
}

func TestListProjects_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().ListProjects(mock.Anything, "", project.State(""), paging.Page{Number: 2, Size: 5}).Return(&project.ProjectList{
		Cards: []project.ProjectCard{*connected, bare}, Total: 6, Counts: project.StateCounts{Active: 6, Archived: 2},
	}, nil).Once()

	resp := setup(t, uc).GetCtx(identitytest.Admin("a1"), "/api/projects?page=2&size=5")

	handlertest.AssertStatus(t, resp, http.StatusOK)
	var body struct {
		Data   []view         `json:"data"`
		Total  int            `json:"total"`
		Counts map[string]int `json:"counts"`
		Page   int            `json:"page"`
		Size   int            `json:"size"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
	require.Equal(t, []view{connectedView, bareView}, body.Data)
	var raw struct {
		Data []map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &raw))
	require.NotContains(t, raw.Data[1], "description")
	require.NotContains(t, raw.Data[1], "last_change")
	require.Equal(t, 6, body.Total)
	require.Equal(t, map[string]int{"active": 6, "archived": 2}, body.Counts)
	require.Equal(t, 2, body.Page)
	require.Equal(t, 5, body.Size)
}

// Отбор по состоянию доходит до usecase; не из словаря — 422 до usecase.
func TestListProjects_State(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().ListProjects(mock.Anything, "", project.StateArchived, paging.Page{Number: 1, Size: paging.DefaultSize}).
		Return(&project.ProjectList{Cards: []project.ProjectCard{}, Total: 0, Counts: project.StateCounts{Active: 3}}, nil).Once()
	api := setup(t, uc)

	resp := api.GetCtx(identitytest.Admin("a1"), "/api/projects?state=archived")

	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.JSONEq(t, `{"data":[],"total":0,"counts":{"active":3,"archived":0},"page":1,"size":20}`, resp.Body.String())
	handlertest.AssertStatus(t, api.GetCtx(identitytest.Admin("a1"), "/api/projects?state=deleted"), http.StatusUnprocessableEntity)
}

// Организация из запроса доходит до usecase; не по образцу — 422 до usecase.
func TestListProjects_Org(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().ListProjects(mock.Anything, "acme", project.State(""), paging.Page{Number: 1, Size: paging.DefaultSize}).
		Return(&project.ProjectList{Cards: []project.ProjectCard{*connected}, Total: 1, Counts: project.StateCounts{Active: 1}}, nil).Once()
	api := setup(t, uc)

	resp := api.GetCtx(identitytest.Admin("a1"), "/api/projects?org=acme")

	handlertest.AssertStatus(t, resp, http.StatusOK)
	var body struct {
		Data  []view `json:"data"`
		Total int    `json:"total"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
	require.Equal(t, []view{connectedView}, body.Data)
	require.Equal(t, 1, body.Total)
	handlertest.AssertStatus(t, api.GetCtx(identitytest.Admin("a1"), "/api/projects?org=Acme_1"), http.StatusUnprocessableEntity)
}

func TestListProjects_Forbidden(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().ListProjects(mock.Anything, "", project.State(""), paging.Page{Number: 1, Size: paging.DefaultSize}).
		Return(nil, &policy.ForbiddenError{Reason: "admin only"}).Once()

	resp := setup(t, uc).GetCtx(identitytest.Client("u1"), "/api/projects")

	handlertest.AssertAPIError(t, resp, http.StatusForbidden, "FORBIDDEN")
}

// Архив и возврат: состояние из тела — флаг usecase, ответ — карточка проекта, как в перечне.
func TestChangeProjectState_OK(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		state    string
		archived bool
	}{
		{"archived", true},
		{"active", false},
	} {
		t.Run(tc.state, func(t *testing.T) {
			t.Parallel()
			uc := mocks.NewMockUsecase(t)
			uc.EXPECT().ChangeProjectState(mock.Anything, "id-1", tc.archived).Return(connected, nil).Once()

			resp := setup(t, uc).PostCtx(identitytest.Admin("a1"), "/api/projects/id-1/state", strings.NewReader(`{"state":"`+tc.state+`"}`))

			handlertest.AssertStatus(t, resp, http.StatusOK)
			var body struct {
				Data view `json:"data"`
			}
			require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
			require.Equal(t, connectedView, body.Data)
		})
	}
}

// Отказы: встроенный проект — PROJECT_BUILTIN с текстом про архив, нет проекта, запись изменилась параллельно, не
// админ; состояние не из словаря — 422 до usecase.
func TestChangeProjectState_Errors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{project.ErrBuiltInArchive, http.StatusConflict, "PROJECT_BUILTIN"},
		{project.ErrNotFound, http.StatusNotFound, "PROJECT_NOT_FOUND"},
		{project.ErrConcurrentUpdate, http.StatusConflict, "PROJECT_CONCURRENT_UPDATE"},
		{&policy.ForbiddenError{Reason: "admin only"}, http.StatusForbidden, "FORBIDDEN"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			t.Parallel()
			uc := mocks.NewMockUsecase(t)
			uc.EXPECT().ChangeProjectState(mock.Anything, "id-1", true).Return(nil, tc.err).Once()

			resp := setup(t, uc).PostCtx(identitytest.Admin("a1"), "/api/projects/id-1/state", strings.NewReader(`{"state":"archived"}`))

			handlertest.AssertAPIError(t, resp, tc.status, tc.code)
		})
	}
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().ChangeProjectState(mock.Anything, "id-1", true).Return(nil, project.ErrBuiltInArchive).Once()
	resp := setup(t, uc).PostCtx(identitytest.Admin("a1"), "/api/projects/id-1/state", strings.NewReader(`{"state":"archived"}`))
	require.Equal(t, "Встроенный проект и его карты не архивируют: они приходят с приложением.", handlertest.DecodeAPIError(t, resp).Detail)
	resp = setup(t, mocks.NewMockUsecase(t)).PostCtx(identitytest.Admin("a1"), "/api/projects/id-1/state", strings.NewReader(`{"state":"deleted"}`))
	handlertest.AssertStatus(t, resp, http.StatusUnprocessableEntity)
}
