package http

import (
	"context"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"git.stit.tech/stit-core-app/backend/internal/domain/auth"
	"git.stit.tech/stit-core-app/backend/internal/platform/authgate"
	"git.stit.tech/stit-core-app/backend/internal/platform/authlimit"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/httpkit"
)

type Usecase interface {
	Login(ctx context.Context, in auth.LoginInput) (*auth.Session, error)
	Refresh(ctx context.Context, refreshToken string) (*auth.Session, error)
	Logout(ctx context.Context, refreshToken string) error
	ChangePassword(ctx context.Context, oldPassword, newPassword string) error
}

type Handler struct {
	uc        Usecase
	cookieCfg authgate.CookieConfig
}

func NewHandler(uc Usecase, cookieCfg authgate.CookieConfig) *Handler {
	return &Handler{uc: uc, cookieCfg: cookieCfg}
}

func Register(api huma.API, h *Handler) {
	huma.Register(api, loginErrors.Declare(httpkit.IssuesSession(httpkit.Public(huma.Operation{
		OperationID: "loginUser",
		Method:      http.MethodPost,
		Path:        "/api/auth/login",
		Tags:        []string{"auth"},
		Summary:     "Аутентификация пользователя (cookie-сессия)",
		Description: "Вход со страницы, адреса которой нет в HTTP_CORS_ORIGINS, — 403 ORIGIN_NOT_ALLOWED без cookie: так " +
			"сервис отсекает подделку входа со страницы соседнего адреса того же сайта. Клиент вне браузера (мобильное " +
			"приложение) входит без заголовка Origin, с Content-Type: application/json. Вход агента командой установки — " +
			"с agent: true: сессия помнит метку агента, и access-токены входа и обновлений её несут.",
	}))), h.login)

	huma.Register(api, refreshErrors.Declare(httpkit.Public(huma.Operation{
		OperationID:   "refreshToken",
		Method:        http.MethodPost,
		Path:          "/api/auth/refresh",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusNoContent,
		Summary:       "Ротация access + refresh cookie",
		Description: "Refresh-токен одноразовый: обновление гасит его и выдаёт следующий. Повтор того же cookie не позже " +
			"окна повтора (SESSION_RETRY_WINDOW, по умолчанию 30 с) после обновления, пока следующий токен не использован, — " +
			"повтор клиента, чей ответ потерян: он проходит, выдаёт новый токен и гасит следующий. Сессию целиком закрывают " +
			"(AUTH_REFRESH_REUSED, вход заново) повтор погашенного токена вне окна, повтор после того, как следующий токен " +
			"обновил сессию, и токен, погашенный повтором, поэтому клиент обновляет сессию последовательно и хранит токен " +
			"последнего ответа.",
	})), h.refresh)

	huma.Register(api, logoutErrors.Declare(httpkit.Public(huma.Operation{
		OperationID:   "logoutUser",
		Method:        http.MethodPost,
		Path:          "/api/auth/logout",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusNoContent,
		Summary:       "Завершение сессии",
	})), h.logout)

	huma.Register(api, changePasswordErrors.Declare(authgate.Secured(huma.Operation{
		OperationID:   "changePassword",
		Method:        http.MethodPost,
		Path:          "/api/auth/change-password",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusNoContent,
		Summary:       "Смена пароля",
		Description: "Смена пароля закрывает все сессии пользователя, и текущую: ответ гасит cookie сессии, дальше — вход " +
			"новым паролем.",
	})), h.changePassword)
}

func (h *Handler) login(ctx context.Context, in *AuthLoginInput) (*AuthLoginOutput, error) {
	result, err := h.uc.Login(ctx, auth.LoginInput{
		Email:    in.Body.Email,
		Password: in.Body.Password,
		Agent:    in.Body.Agent,
	})
	if err != nil {
		return nil, authErrors.Map(err)
	}
	out := &AuthLoginOutput{
		SetCookie: authgate.BuildAuthCookies(result.AccessToken, result.RefreshToken, h.cookieCfg),
	}
	out.Body.Data.FromEntity(result.User)
	return out, nil
}

func (h *Handler) refresh(ctx context.Context, in *AuthRefreshInput) (*AuthRefreshOutput, error) {
	result, err := h.uc.Refresh(ctx, in.RefreshToken)
	if err != nil {
		return nil, authErrors.Map(err)
	}
	return &AuthRefreshOutput{
		SetCookie: authgate.BuildAuthCookies(result.AccessToken, result.RefreshToken, h.cookieCfg),
	}, nil
}

// Logout доменных ошибок не отдаёт: битый, погашенный и пустой refresh — тоже выход; ошибка — сбой хранилища.
func (h *Handler) logout(ctx context.Context, in *AuthLogoutInput) (*AuthLogoutOutput, error) {
	if err := h.uc.Logout(ctx, in.RefreshToken); err != nil {
		return nil, authErrors.Map(err)
	}
	return &AuthLogoutOutput{SetCookie: authgate.BuildExpiredAuthCookies(h.cookieCfg)}, nil
}

func (h *Handler) changePassword(ctx context.Context, in *AuthChangePasswordInput) (*AuthChangePasswordOutput, error) {
	if err := h.uc.ChangePassword(ctx, in.Body.OldPassword, in.Body.NewPassword); err != nil {
		return nil, authErrors.Map(err)
	}
	return &AuthChangePasswordOutput{SetCookie: authgate.BuildExpiredAuthCookies(h.cookieCfg)}, nil
}

// authErrors переводит все ошибки домена (archtest), таблица операции объявляет коды своего usecase; неверный старый
// пароль — ошибка поля (422), а не 401: сессия цела.
var (
	invalidCredentialsRule = httpkit.ErrorRule{Err: auth.ErrInvalidCredentials, Status: http.StatusUnauthorized, Code: "AUTH_INVALID_CREDENTIALS", Detail: "Неверный адрес электронной почты или пароль. Проверьте их и войдите снова."}
	accountLockedRule      = httpkit.ErrorRule{Err: auth.ErrAccountLocked, Status: http.StatusTooManyRequests, Code: "AUTH_ACCOUNT_LOCKED", Detail: "Вход временно заблокирован после нескольких неудачных попыток. Подождите и попробуйте снова."}
	refreshExpiredRule     = httpkit.ErrorRule{Err: auth.ErrRefreshExpired, Status: http.StatusUnauthorized, Code: "AUTH_REFRESH_EXPIRED", Detail: "Срок действия входа истек. Войдите заново."}
	refreshReusedRule      = httpkit.ErrorRule{Err: auth.ErrRefreshReused, Status: http.StatusUnauthorized, Code: "AUTH_REFRESH_REUSED", Detail: "Вход больше не действует. Войдите заново."}
	refreshInvalidRule     = httpkit.ErrorRule{Err: auth.ErrRefreshInvalid, Status: http.StatusUnauthorized, Code: "AUTH_REFRESH_INVALID", Detail: "Вход не найден или больше не действует. Войдите заново."}
	weakPasswordRule       = httpkit.ErrorRule{Err: auth.ErrWeakPassword, Status: http.StatusUnprocessableEntity, Code: "AUTH_WEAK_PASSWORD", Detail: "Пароль слишком простой. Число знаков в пароле: не меньше " + strconv.Itoa(policy.MinPasswordLen) + ".", Field: "body.new_password"}
	passwordTooLongRule    = httpkit.ErrorRule{Err: auth.ErrPasswordTooLong, Status: http.StatusUnprocessableEntity, Code: "AUTH_PASSWORD_TOO_LONG", Detail: "Пароль слишком длинный. Придумайте пароль покороче.", Field: "body.new_password"}
	wrongOldPasswordRule   = httpkit.ErrorRule{Err: auth.ErrWrongOldPassword, Status: http.StatusUnprocessableEntity, Code: "AUTH_INVALID_OLD_PASSWORD", Detail: "Текущий пароль указан неверно. Проверьте его и повторите.", Field: "body.old_password"}
	userNotFoundRule       = httpkit.ErrorRule{Err: auth.ErrUserNotFound, Status: http.StatusNotFound, Code: "AUTH_USER_NOT_FOUND", Detail: "Пользователь не найден. Проверьте, что его не удалили."}
	concurrentUpdateRule   = httpkit.ErrorRule{Err: auth.ErrConcurrentUpdate, Status: http.StatusConflict, Code: "AUTH_CONCURRENT_UPDATE", Detail: "Учетную запись изменили одновременно с вами. Повторите действие."}
	busyRule               = httpkit.ErrorRule{Err: auth.ErrBusy, Status: http.StatusServiceUnavailable, Code: "AUTH_BUSY", Detail: "Система сейчас перегружена. Подождите немного и повторите действие."}

	authErrors = httpkit.NewErrorMap(invalidCredentialsRule, accountLockedRule, refreshExpiredRule, refreshReusedRule,
		refreshInvalidRule, weakPasswordRule, passwordTooLongRule, wrongOldPasswordRule, userNotFoundRule, concurrentUpdateRule,
		busyRule, authgate.ForbiddenRule)

	loginErrors          = httpkit.NewErrorMap(invalidCredentialsRule, accountLockedRule, busyRule, authlimit.Rule)
	refreshErrors        = httpkit.NewErrorMap(refreshExpiredRule, refreshReusedRule, refreshInvalidRule, authlimit.Rule)
	logoutErrors         = httpkit.NewErrorMap(authlimit.Rule)
	changePasswordErrors = httpkit.NewErrorMap(weakPasswordRule, passwordTooLongRule, wrongOldPasswordRule, accountLockedRule,
		userNotFoundRule, concurrentUpdateRule, busyRule, authgate.ForbiddenRule, authlimit.Rule)
)
