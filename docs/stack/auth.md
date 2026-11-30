---
id: stack.auth
kind: auth
name: auth
status: draft
identity: own
---

# Auth — аутентификация и авторизация

`identity: own` — учётная запись живёт в этом сервисе: домены идентичности шаблона (`auth`, `user`,
`verification`; механика — в китах authnkit, bruteforcekit, httpkit) остаются и растут по артефактам strategy.
Пользователь установки один: вход по логину и паролю, одна роль с полными правами, совместной работы нет.

## Authn
Cookie-сессия шаблона: вход по адресу и паролю (хэш Argon2id) ставит cookie `access_token` (JWT) и
`refresh_token` с `SameSite=Strict`; refresh ротируется (`POST /api/auth/refresh`, authnkit/session).
Изменяющий запрос с cookie сессии проходит только с `Origin` из `HTTP_CORS_ORIGINS`, иначе — 403
`ORIGIN_NOT_ALLOWED`; клиент вне браузера с cookie сессии шлёт `Origin` из списка. Вне `APP_ENV=dev` cookie —
только с `Secure` (`config.Guard`). Сроки — дефолты китов: `JWT_ACCESS_TTL=15m`, `JWT_LEEWAY=60s`, окно повтора
refresh `SESSION_RETRY_WINDOW=30s`. Регистрация (`POST /api/auth/register`) публична, на занятый адрес отвечает
409 (`SECURITY.md` § Принятые компромиссы).

## Authgate
`internal/platform/authgate` — как в скелете: операция под сессией (`authgate.Secured`) получает principal из
контекста (`identity.From`). Публичные операции — с пометкой `httpkit.Public`: вход, выход, refresh, регистрация,
подтверждение адреса, запрос и подтверждение сброса пароля.

## Roles
Роли шаблона — `admin` и `client` (`internal/platform/identity`): `seed-admin` заводит `admin`, регистрация —
`client`. Проверка — policy-слой доменов (`policy.go`).

## Seed-admin
`cmd/seed-admin` — `user.Usecase.EnsureAdmin` из `SEED_ADMIN_EMAIL`, `SEED_ADMIN_PASSWORD` и `SEED_ADMIN_NAME`
(по умолчанию `Admin`). Логин и пароль задаёт первый запуск установки. Публичного пути сделать admin нет.

## Brute-force
bruteforcekit стоит на входе и смене пароля и считает неудачи в двух разрезах. Пара «субъект и адрес»:
`BRUTEFORCE_MAX_FAILURES=5` неудач в окне блокируют её на `BRUTEFORCE_LOCK_DURATION=15m`. Субъект по всем адресам:
`BRUTEFORCE_SUBJECT_MAX_FAILURES=20` попыток блокируют его на `BRUTEFORCE_SUBJECT_LOCK_DURATION=1m`. Сбой guard'а
на входе — fail-closed, очистка — джоб кита. Лимит клиента на `/api/auth/*` — `HTTP_AUTH_RATE_LIMIT_RPS=5` и
`HTTP_AUTH_RATE_LIMIT_BURST=10` (`internal/platform/authlimit`), клиент — IP по `HTTP_TRUST_PROXY_HOPS`. Письма
сброса в один ящик — не чаще `PASSWORD_RESET_MAIL_PAUSE=5m`. Полная очередь Argon2id — 503 `<ДОМЕН>_BUSY` с
`Retry-After`. Все значения — дефолты.

## Generates
- authgate-wiring и middleware (`internal/platform/authgate`), authnkit-провайдеры (Argon2id, JWT, сессии) — как
  в скелете.
- `own`: домены `auth`, `user`, `verification`, `cmd/seed-admin`, bruteforce guard и cleanup-джоб остаются в
  графе `cmd/api`.
