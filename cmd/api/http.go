package main

import (
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"go.uber.org/fx"

	"git.stit.tech/stit-core/golibinfra/httpkit"

	authhttp "git.stit.tech/stit-core-app/backend/internal/domain/auth/delivery/http"
	exchangehttp "git.stit.tech/stit-core-app/backend/internal/domain/exchange/delivery/http"
	projecthttp "git.stit.tech/stit-core-app/backend/internal/domain/project/delivery/http"
	userhttp "git.stit.tech/stit-core-app/backend/internal/domain/user/delivery/http"
	"git.stit.tech/stit-core-app/backend/internal/platform/authlimit"
	appconfig "git.stit.tech/stit-core-app/backend/internal/platform/config"
)

// httpModule — HTTP-вход сервиса. fx выполняет Invoke модулей раньше корневого хука сервера
// httpkit: зависимости хендлеров стартуют до HTTP и гасятся после него, где бы они ни были.
var httpModule = fx.Module(
	"cmd/api",
	fx.Provide(middlewares),
	fx.Invoke(registerHTTP),
)

// middlewares — middleware сервиса внутри цепочки httpkit: no-store снаружи, чтобы его получил и отказ лимита.
func middlewares(app *appconfig.App) httpkit.Middlewares {
	return httpkit.Middlewares{noStore, authlimit.Middleware(app.AuthRateLimit)}
}

// apiPathPrefix — пути операций доменов: их ответы несут данные учётных записей.
const apiPathPrefix = "/api/"

// noStore — общий кэш и история браузера не держат ответы операций доменов.
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, apiPathPrefix) {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

type httpHandlers struct {
	fx.In

	User     *userhttp.Handler
	Auth     *authhttp.Handler
	Project  *projecthttp.Handler
	Exchange *exchangehttp.Handler
}

// registerHTTP — единственный набор операций API: его регистрирует сервис, а тесты собирают
// по нему API без БД и брокера (хендлеры пустые — huma нужны только их типы).
func registerHTTP(api huma.API, h httpHandlers) {
	userhttp.Register(api, h.User)
	authhttp.Register(api, h.Auth)
	projecthttp.Register(api, h.Project)
	exchangehttp.Register(api, h.Exchange)
}
