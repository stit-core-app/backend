package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/user"
	userhttp "git.stit.tech/stit-core-app/backend/internal/domain/user/delivery/http"
	"git.stit.tech/stit-core-app/backend/internal/domain/user/delivery/http/mocks"
	"git.stit.tech/stit-core-app/backend/internal/platform/authgate"
	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/ptrkit"
	"git.stit.tech/stit-core/golibinfra/testkit/handlertest"
)

func setup(t *testing.T, uc *mocks.MockUsecase) handlertest.API {
	t.Helper()
	return handlertest.NewAPI(t, func(api huma.API) {
		userhttp.Register(api, userhttp.NewHandler(uc))
	}, handlertest.WithSecuritySchemes(authgate.CookieScheme(identitytest.Extract)))
}

// callerIs — ctx usecase несёт identity вызывающего: по ней решает policy.
func callerIs(userID string) any {
	return mock.MatchedBy(func(ctx context.Context) bool {
		id, ok := identity.From(ctx)
		return ok && id.UserID == userID
	})
}

var createdAt = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func alice() *user.User {
	return &user.User{
		ID: "u1", Email: "a@b.com", PasswordHash: "hash:secret", Name: "Alice", Status: user.StatusActive, Role: identity.RoleClient,
		Version: 3, EmailVerified: true, CreatedAt: createdAt, UpdatedAt: createdAt.Add(time.Hour),
	}
}

// view — пользователь в ответе глазами клиента: теги свои, а не из кода.
type view struct {
	ID            string    `json:"id"`
	Email         string    `json:"email"`
	EmailVerified bool      `json:"email_verified"`
	Name          string    `json:"name"`
	Role          string    `json:"role"`
	Status        string    `json:"status"`
	Version       int       `json:"version"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

var aliceView = view{
	ID: "u1", Email: "a@b.com", EmailVerified: true, Name: "Alice", Role: "client", Status: "active", Version: 3,
	CreatedAt: createdAt, UpdatedAt: createdAt.Add(time.Hour),
}

// data разбирает поле data ответа; поле вне T — провал: ответ не отдаёт лишнего (хэш пароля).
func data[T any](t *testing.T, resp *httptest.ResponseRecorder) T {
	t.Helper()
	var body struct {
		Data json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
	dec := json.NewDecoder(bytes.NewReader(body.Data))
	dec.DisallowUnknownFields()
	var v T
	require.NoError(t, dec.Decode(&v))
	return v
}

func TestGetByID_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().GetByID(callerIs("a1"), "u1").Return(alice(), nil).Once()
	api := setup(t, uc)

	resp := api.GetCtx(identitytest.Admin("a1"), "/api/users/u1")
	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.Equal(t, aliceView, data[view](t, resp))
}

func TestGetByID_Forbidden(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().GetByID(callerIs("u2"), "u1").Return(nil, &policy.ForbiddenError{Reason: "not self"}).Once()
	api := setup(t, uc)

	resp := api.GetCtx(identitytest.Client("u2"), "/api/users/u1")
	handlertest.AssertAPIError(t, resp, http.StatusForbidden, "FORBIDDEN")
}

func TestGetByID_NotFound(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().GetByID(callerIs("a1"), "u1").Return(nil, user.ErrNotFound).Once()
	api := setup(t, uc)

	resp := api.GetCtx(identitytest.Admin("a1"), "/api/users/u1")
	handlertest.AssertAPIError(t, resp, http.StatusNotFound, "USER_NOT_FOUND")
}

func TestMe_OK(t *testing.T) {
	t.Parallel()
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().Me(callerIs("u1")).Return(alice(), nil).Once()
	api := setup(t, uc)

	resp := api.GetCtx(identitytest.Client("u1"), "/api/users/me")
	handlertest.AssertStatus(t, resp, http.StatusOK)
	require.Equal(t, aliceView, data[view](t, resp))
}

// Операция под Security: запрос без сессии отвечает 401 до usecase — строгий мок без ожиданий.
func TestMe_Unauthenticated(t *testing.T) {
	t.Parallel()
	api := setup(t, mocks.NewMockUsecase(t))

	resp := api.Get("/api/users/me")
	handlertest.AssertAPIError(t, resp, http.StatusUnauthorized, "UNAUTHORIZED")
}

func TestUpdate_OK(t *testing.T) {
	t.Parallel()
	renamed := alice()
	renamed.Name, renamed.Status, renamed.Version = "New", user.StatusBlocked, 4
	uc := mocks.NewMockUsecase(t)
	uc.EXPECT().Update(callerIs("a1"), "u1", user.UpdateInput{Name: ptrkit.Of("New"), Status: ptrkit.Of(user.StatusBlocked), Version: 3}).
		Return(renamed, nil).Once()
	api := setup(t, uc)

	resp := api.PatchCtx(identitytest.Admin("a1"), "/api/users/u1", strings.NewReader(`{"name":"New","status":"blocked","version":3}`))
	handlertest.AssertStatus(t, resp, http.StatusOK)
	want := aliceView
	want.Name, want.Status, want.Version = "New", "blocked", 4
	require.Equal(t, want, data[view](t, resp), "the client sends the next PATCH with this version")
}

func TestUpdate_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"client changes status", &policy.ForbiddenError{Reason: "admin only"}, http.StatusForbidden, "FORBIDDEN"},
		{"no fields", user.ErrNoUpdateFields, http.StatusBadRequest, "USER_NO_UPDATE_FIELDS"},
		{"name with NUL", user.ErrInvalidName, http.StatusUnprocessableEntity, "USER_INVALID_NAME"},
		{"unknown id", user.ErrNotFound, http.StatusNotFound, "USER_NOT_FOUND"},
		{"stale version", user.ErrConcurrentUpdate, http.StatusConflict, "USER_CONCURRENT_UPDATE"},
		{"transition not allowed", user.ErrInvalidStatusTransition, http.StatusConflict, "USER_INVALID_STATUS_TRANSITION"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc := mocks.NewMockUsecase(t)
			uc.EXPECT().Update(callerIs("a1"), "u1", mock.Anything).Return(nil, tc.err).Once()
			api := setup(t, uc)

			resp := api.PatchCtx(identitytest.Admin("a1"), "/api/users/u1", strings.NewReader(`{"status":"active","version":1}`))
			handlertest.AssertAPIError(t, resp, tc.status, tc.code)
		})
	}
}

func TestUpdate_InvalidBody(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		body     string
		location string
	}{
		{"unknown status", `{"status":"deleted","version":1}`, "body.status"},
		{"empty name", `{"name":"","version":1}`, "body.name"},
		{"name over 200 characters", fmt.Sprintf(`{"name":%q,"version":1}`, strings.Repeat("я", 201)), "body.name"},
		{"no version", `{"name":"new"}`, "body"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			api := setup(t, mocks.NewMockUsecase(t))

			resp := api.PatchCtx(identitytest.Admin("a1"), "/api/users/u1", strings.NewReader(tc.body))
			handlertest.AssertAPIError(t, resp, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
			errs := handlertest.DecodeAPIError(t, resp).Errors
			require.Len(t, errs, 1)
			require.Equal(t, tc.location, errs[0].Location)
		})
	}
}
