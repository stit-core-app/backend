---
id: stack.dependencies
kind: dependencies
name: dependencies
status: draft
---

# Dependencies — зависимости и ёмкость

## golibinfra kits
golibinfra `v1.9.0`. Граф `cmd/api` — набор шаблона целиком:

| Kit | Зачем |
|---|---|
| `telemetry` | метрики, трейсы и копия логов по OTLP; без коллектора — `OTEL_SDK_DISABLED=true` |
| `logkit` | структурные логи в stdout, маскирование |
| `pgkit` | пул Postgres, транзакции, проба `/ready`, миграции |
| `natskit` | JetStream: публикация из outbox, подписчики, проба `/ready` |
| `httpkit` | HTTP-сервер huma + chi, контракт ошибок, проверка `Origin` |
| `timerkit` | периодические джобы: дренаж outbox, очистка сессий, brute-force и аудита |
| `authnkit` (с `session`) | Argon2id, JWT доступа, cookie-сессии с ротацией refresh |
| `bruteforcekit` | защита входа и сброса пароля от перебора |
| `auditkit` | журнал security-значимых операций |
| `clockkit` | часы для доменов и тестов |
| `outboxkit` | outbox доменов в Postgres → NATS |
| `healthkit` | `/health` и `/ready` |

В коде доменов — ещё `bizmetric` (сигналы под алерт).

## Что НЕ подключено
`cachekit` (Redis), `storagekit` (S3, MinIO), `flagkit`, `httpclient`: их env сервис не читает. Одному человеку на
установке хватает кэша в памяти процесса, материалы заказчика лежат в стратегии, а не в объектном хранилище.

## External runtime deps
- **Postgres** — обязателен: учётная запись, сессии, карты методов и общий контекст; DSN — `PG_DSN`.
- **NATS JetStream** — шина событий доменов через outbox; адрес — `NATS_URL`, стримы — `NATS_JS_STREAM_NAMES`.

Внешних интеграций (платёжки, провайдеры, сторонние API) нет. Redis и S3 не нужны.

## Capacity
Одна установка на компьютер, один пользователь: `api` — одна реплика, пул `PG_MAX_CONNS=10` (дефолт кита) с
запасом. Память стека варианта А — порядка 0,2 ГБ: грубая оценка, не измерена; нагрузка — правки одного человека и агента, без ожиданий по rps.

## Generates
- киты графа `cmd/api` — как в скелете: конфиги в `kitConfigs`, модули `infraModules` и `platformModules`, пробы
  `healthkit.ProvideProbe(pgkit.Probe)` и `natskit.ProvideProbe("")`; кита вне таблицы в графе нет.
- зависимости кита графа (Postgres, NATS) поднимают boot-тест, smoke-стек и `make local-deps-up` (`scripts/tools/kits.sh`).
- generic-примитив — в golibinfra, не в сервис (CLAUDE.md § Стиль кода).
