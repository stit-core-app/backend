---
id: stack.runtime
kind: runtime
name: runtime
status: stable
---

# Runtime — что крутится в cmd/api

## Entrypoints
Один бинарь `cmd/api`, одна `fx.Lifecycle`, отдельного worker-процесса нет:
- HTTP-сервер huma + chi на `HTTP_ADDR` — API кабинета и агента;
- дренаж outbox доменов `user` и `verification` в NATS;
- durable-подписчики NATS домена `verification`;
- периодические джобы китов и доменов.

## Lifecycle
Композиция `cmd/api/main.go` — как в скелете: `infraModules` (telemetry первым, logkit, pgkit, natskit, httpkit,
timerkit), `platformModules` (config, authgate, сессии, brute-force, аудит, часы, платформа событий, пробы
`/ready` Postgres и NATS), `domainModules` (`user`, `auth`, `verification`), затем `httpModule`; `fx.Invoke` —
`checkStopBudget` и `logStart`. Джобы — `timerkit.ProvideJob` в модулях-владельцах: дренаж outbox
(`OUTBOX_INTERVAL=1s`), очистка сессий (`SESSION_CLEANUP_INTERVAL=1h`), brute-force
(`BRUTEFORCE_CLEANUP_INTERVAL=5m`), ретеншн аудита, очистка ссылок `verification`. Модули доменов карт встают в
`domainModules` через `scaffold`.

## Shutdown
`fx.StopTimeout` — 30s: HTTP — не больше ⅔ (`HTTP_SHUTDOWN_DRAIN_DELAY=0s` — балансировщика перед сервисом нет,
`HTTP_SHUTDOWN_TIMEOUT=10s`), дренаж NATS — `NATS_DRAIN_TIMEOUT=10s`, не больше трети. Порядок хуков задают киты и
fx: HTTP гасится первым (`docs/reference/architecture.md § fx`).

## Generates
- композиция `cmd/api/main.go` — `fx.New` с модулями скелета; модули доменов карт добавляет `scaffold`.
- регистрация подписчиков `verification` и джобов китов и доменов — как в скелете.
- бюджет остановки `stopTimeout = 30s` и `checkStopBudget` — как в скелете.
