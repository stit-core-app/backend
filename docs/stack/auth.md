---
id: stack.auth
kind: auth
name: auth
status: stable
identity: own
---

# Auth — аутентификация и авторизация

`identity: own` — учётная запись живёт в этом сервисе: домены идентичности шаблона (`auth`, `user`,
`verification`; механика — в китах authnkit, bruteforcekit, httpkit) остаются и растут по артефактам strategy.
Пользователь установки один: вход по логину и паролю, одна роль с полными правами, совместной работы нет.

## Authn
Cookie-сессия шаблона (authnkit/session): вход по адресу и паролю (хэш Argon2id) выдаёт cookie с access-JWT и
refresh-токеном; refresh ротируется (`POST /api/auth/refresh`). Окно access-токена — `JWT_ACCESS_TTL=15m` и
`JWT_LEEWAY=60s`: после выхода или смены пароля access действует до `exp` — для одного пользователя на своём
компьютере окно принято. Окно повтора refresh — `SESSION_RETRY_WINDOW=30s` (дефолт кита), принято. Изменяющий
запрос с cookie без разрешённого `Origin` кабинета — 403 `ORIGIN_NOT_ALLOWED`; агент входит тем же логином и
паролем и шлёт `Origin` кабинета. Учётную запись заводит установка; ручка регистрации шаблона открыта, продукту она не нужна —
бэклог `single-user-login`. Регистрация на занятый адрес — 409 (`SECURITY.md` § Принятые компромиссы). Вне `APP_ENV=dev` cookie —
только с `Secure` (`config.Guard`).

## Authgate
`internal/platform/authgate` — как в скелете: middleware достаёт principal из cookie сессии, хендлеры получают его
из контекста; публичные роуты — `/api/auth/*` входа, регистрации, refresh, подтверждения адреса и сброса пароля,
`/health`, `/ready`; остальное `/api` — только с сессией.

## Roles
Роли шаблона `admin` и `client` (`pkg/policy`). Учётная запись установки — `admin` с полными правами, её заводит
`seed-admin`; `client` продукту не нужен. Проверка — policy-слой доменов (`policy.go`, `pkg/policy`). Роли
«владелец» и «наблюдатель» встанут на RBAC authnkit, когда в продукте появится совместная работа.

## Seed-admin
`cmd/seed-admin` — идемпотентный upsert единственной учётной записи из `SEED_ADMIN_EMAIL`, `SEED_ADMIN_PASSWORD`
(`SEED_ADMIN_NAME`, по умолчанию `Admin`); логин и пароль задаёт первый запуск установки. Публичного пути сделать
admin нет.

## Brute-force
bruteforcekit защищает вход и запросы сброса пароля: на учётную запись — `BRUTEFORCE_MAX_FAILURES=5` за
`BRUTEFORCE_LOCK_DURATION=15m`, на субъект — `BRUTEFORCE_SUBJECT_MAX_FAILURES=20` за
`BRUTEFORCE_SUBJECT_LOCK_DURATION=1m`; сбой guard'а на входе — fail-closed; очистка — джоб
`BRUTEFORCE_CLEANUP_INTERVAL=5m`. Лимит клиента на `/api/auth/*` — `HTTP_AUTH_RATE_LIMIT_*` по дефолтам шаблона
(5 rps, запас 10): вход слушает только 127.0.0.1 установки, поток с многих адресов к нему не доходит. Полная
очередь Argon2id — 503 `<ДОМЕН>_BUSY` с `Retry-After`, как в шаблоне.

## Generates
- authgate-wiring и middleware (`internal/platform/authgate`), authnkit-провайдеры (Argon2id, JWT, сессии) — как
  в скелете.
- `own`: домены `auth`, `user`, `verification`, `cmd/seed-admin`, bruteforce guard и cleanup-джоб остаются в
  графе `cmd/api`.
