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
| `telemetry` | метрики, трейсы и копия логов по OTLP; без коллектора — `OTEL_SDK_DISABLED=true`, с ним — `OTEL_SERVICE_NAME` |
| `logkit` | структурные логи в stdout, маскирование |
| `pgkit` | пул Postgres, транзакции, проба `/ready`, миграции |
| `natskit` | JetStream: публикация из outbox, подписчики, проба `/ready` |
| `httpkit` | HTTP-сервер huma + chi, контракт ошибок, проверка `Origin`, `/health` и `/ready` |
| `timerkit` | периодические джобы: дренаж и партиции outbox, очистка сессий, brute-force, ссылок и аудита |
| `authnkit` (с `session`) | Argon2id, JWT доступа, cookie-сессии с ротацией refresh |
| `bruteforcekit` | защита входа и смены пароля от перебора (сброс пароля она не считает) |
| `auditkit` | журнал security-значимых операций |
| `clockkit` | часы для доменов и тестов |
| `outboxkit` | outbox доменов в Postgres → NATS |
| `healthkit` | пробы зависимостей для `/ready` |

В коде доменов — ещё `bizmetric` (сигналы под алерт).

## Что НЕ подключено
`cachekit` (Redis), `storagekit` (S3, MinIO), `flagkit`, `httpclient`: их env сервис не читает. Кэша, в том числе в
памяти процесса, у сервиса нет: данные он читает из Postgres. Материалы заказчика лежат в стратегии, а не в объектном
хранилище.

## External runtime deps
Поведение при отказе взято из кода и README китов, вживую не проверено.

- **Postgres** — обязателен: учётная запись, сессии, аудит и outbox, а с доменами карт — и карты. DSN — `PG_DSN`.
  Без базы сервис не стартует: соединение он проверяет сразу и ждёт не дольше `PG_CONNECT_TIMEOUT=10s`. База пропала
  после старта — операции, которым она нужна, отвечают 500 (вход тоже: при сбое guard попытку не пропускает),
  `/ready` — 503, а `/health` — 200. Таймауты — `persistence.md` § Connection pool.
- **NATS JetStream** — шина событий доменов через outbox; `NATS_URL`, `NATS_JETSTREAM_ENABLED=true`,
  `NATS_JS_STREAM_NAMES`. Без шины, без JetStream или без стрима домена-публикатора сервис не стартует. Шина пропала
  после старта — HTTP работает, события копятся в outbox и уходят, когда она вернётся: сбой шины целиком не тратит
  попытки `OUTBOX_MAX_ATTEMPTS`. `/ready` отвечает 503, переподключение — без предела попыток
  (`NATS_MAX_RECONNECTS=-1`).

Внешних интеграций (платёжки, почтовый сервер, провайдеры, сторонние API) нет. Redis и S3 не нужны.

Решено: в образ бэкенда входят утилиты слоя и печать PDF — Python 3.11+ с PyYAML и jsonschema, git и Chromium.
Утилиту слоя сервис берёт из своего образа, код из папки проекта не запускает (`service.md` § Binaries). В образе
ничего из этого нет, и код их не вызывает — бэклог `layer-tools-image`. Коммит в папке проекта делает человек или его
агент, поэтому нужен ли в образе git — вопрос в `state/service.md`.

## Capacity
Одна установка, один пользователь: `api` — одна реплика, пул `PG_MAX_CONNS=10` (дефолт кита) с запасом, ожиданий по
rps нет: нагрузка — правки одного человека и его агента.

Память не измерена. Грубая оценка стека — порядка 0,2 ГБ, и в неё не входят хэши паролей Argon2id, утилиты слоя и
Chromium. Каждый хэш занимает 64 МиБ (`ARGON2_MEMORY_KIB=65536`), одновременно их не больше
`max(1, GOMAXPROCS/ARGON2_THREADS)`. С `ARGON2_THREADS=4` на 16 ядрах это четыре хэша, до 256 МиБ.

## Generates
- киты графа `cmd/api` — как в скелете: конфиги в `kitConfigs`, модули `infraModules` и `platformModules`, пробы
  `healthkit.ProvideProbe(pgkit.Probe)` и `natskit.ProvideProbe("")`; кита вне таблицы в графе нет.
- зависимости кита графа (Postgres, NATS) поднимают boot-тест, smoke-стек и `make local-deps-up` (`scripts/tools/kits.sh`).
- generic-примитив — в golibinfra, не в сервис (CLAUDE.md § Стиль кода).
