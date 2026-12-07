---
id: stack.runtime
kind: runtime
name: runtime
status: stable
---

# Runtime — что крутится в cmd/api

## Entrypoints
Один бинарь `cmd/api`, одна `fx.Lifecycle`, отдельного worker-процесса нет:
- HTTP-сервер huma + chi на `HTTP_ADDR` — API кабинета и агента пользователя;
- дренаж outbox домена `user` в NATS;
- периодические джобы китов и доменов.

## Lifecycle
Композиция `cmd/api/main.go` — как в скелете: `infraModules` (telemetry первым, logkit, pgkit, natskit, httpkit,
timerkit), `platformModules` (config, authgate, сессии, brute-force, аудит, часы, платформа событий, пробы
`/ready` Postgres и NATS), `domainModules` (`user`, `auth`, `project`, `xpm`, `journal`, `comment`, `finding`,
`exchange`), затем `httpModule`; `fx.Invoke` — `checkStopBudget` и `logStart`. Новый домен встаёт в `domainModules`
через `scaffold`.

Условия старта и исключения — в `config.md` § Required env. Частям графа выше нужны три условия:
- джобу очистки аудита — срок `AUDIT_RETENTION_DAYS`;
- outbox — `NATS_JETSTREAM_ENABLED=true` и стрим `NATS_JS_STREAM_NAMES`;
- телеметрии — `OTEL_SDK_DISABLED=true` или `OTEL_SERVICE_NAME`.

Джобы — `timerkit.ProvideJob` в модулях-владельцах:

| Джоб | Период |
|---|---|
| дренаж outbox — `outboxkit.publisher.<домен>` у `user` | `OUTBOX_INTERVAL=1s` |
| партиции outbox — `outboxkit.partition-keeper.<таблица>` у `outbox_user`: текущий и следующий месяц | на старте и раз в сутки |
| удаление старых партиций outbox — `outboxkit.retention.<таблица>` | раз в сутки, только при `OUTBOX_RETENTION_MONTHS` больше `0`. Решено: `0` — события хранятся всегда, поэтому джоба нет |
| очистка сессий — `authnkit.session.cleanup` | `SESSION_CLEANUP_INTERVAL=1h` |
| очистка счётчиков brute-force — `bruteforcekit.cleanup` | `BRUTEFORCE_CLEANUP_INTERVAL=5m` |
| удаление записей аудита старше `AUDIT_RETENTION_DAYS` (решено: 30 дней) — `auditkit.retention` | раз в час |
| отставшие файлы карт догоняют базу — `exchange.map_files_catchup` | на старте и `MAP_FILES_CATCHUP_INTERVAL=5m` |
| встроенные проекты: файлы карт описи, которых нет в базе, — в папку данных, карты папок — в базу; `exchange.builtin_project` | на старте и `MAP_FILES_CATCHUP_INTERVAL=5m`; без `APP_DATA_DIR` — ничего |

Правку в файлы карты пишет шаг сразу после коммита правки, а отставшие файлы тот же шаг дописывает при старте и по
таймеру `exchange.map_files_catchup`; порядок записи — `persistence.md` § Engine.

## Shutdown
`fx.StopTimeout` — 30s: HTTP — не больше ⅔ (дефолты `HTTP_SHUTDOWN_DRAIN_DELAY=0s` и
`HTTP_SHUTDOWN_TIMEOUT=10s`), дренаж NATS — `NATS_DRAIN_TIMEOUT=10s`, не больше трети. Порядок хуков задают киты и
fx: HTTP гасится первым (`docs/reference/architecture.md § fx`).

## Generates
- композиция `cmd/api/main.go` — `fx.New` с модулями скелета; модули доменов карт добавляет `scaffold`.
- регистрация джобов китов и доменов — как в скелете.
- бюджет остановки `stopTimeout = 30s` и `checkStopBudget` — как в скелете.
