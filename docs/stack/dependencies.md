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
| `timerkit` | периодические джобы: дренаж и партиции outbox, очистка сессий, brute-force и аудита |
| `authnkit` (с `session`) | Argon2id, JWT доступа, cookie-сессии с ротацией refresh |
| `bruteforcekit` | защита входа и смены пароля от перебора |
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

- **Postgres** — обязателен: учётная запись, сессии, аудит, outbox и карты проектов. DSN — `PG_DSN`.
  Без базы сервис не стартует: соединение он проверяет сразу и ждёт не дольше `PG_CONNECT_TIMEOUT=10s`. База пропала
  после старта — операции, которым она нужна, отвечают 500 (вход тоже: при сбое guard попытку не пропускает),
  `/ready` — 503, а `/health` — 200. Таймауты — `persistence.md` § Connection pool.
- **NATS JetStream** — шина событий доменов через outbox; `NATS_URL`, `NATS_JETSTREAM_ENABLED=true`,
  `NATS_JS_STREAM_NAMES`. Без шины, без JetStream или без стрима домена-публикатора сервис не стартует. Шина пропала
  после старта — HTTP работает, события копятся в outbox и уходят, когда она вернётся: сбой шины целиком не тратит
  попытки `OUTBOX_MAX_ATTEMPTS`. `/ready` отвечает 503, переподключение — без предела попыток
  (`NATS_MAX_RECONNECTS=-1`).
- **Папка проектов** — форки стратегии заказчиков, том установки (`PROJECTS_DIR`, `config.md` § Карты) на запись:
  сервис читает её и пишет файлы карт. Не задана — подключение проекта и загрузка карт отвечают 503, карты в базе
  читаются. Форк не читается с правами сервиса или лежит вне папки — загрузка отвечает 503, утилита слоя не
  отработала — 502, карта не прошла её проверку — 422. Запись в папку не прошла — правка сохранена, отказ — в логе,
  файлы допишет таймер.

Внешних интеграций (платёжки, почтовый сервер, провайдеры, сторонние API) нет. Redis и S3 не нужны.

В образе бэкенда — Python 3.13 с PyYAML и jsonschema и утилита слоя КПО (`service.md` § Binaries): пакет
`internal/platform/layertool` зовёт её подпроцессом, сети она не просит. git и Chromium в образе нет: коммит в папке проекта
делает человек или его агент, печать PDF — бэклог `layer-pdf`.

## Capacity
Одна установка, один пользователь: `api` — одна реплика, пул `PG_MAX_CONNS=10` (дефолт кита) с запасом, ожиданий по
rps нет: нагрузка — правки одного человека и его агента.

Память не измерена. Грубая оценка стека — порядка 0,2 ГБ, и в неё не входят хэши паролей Argon2id и утилита слоя:
запуск `check` — около 40 МБ и четверть секунды. Каждый хэш занимает 64 МиБ (`ARGON2_MEMORY_KIB=65536`), одновременно
их не больше `max(1, GOMAXPROCS/ARGON2_THREADS)`. С `ARGON2_THREADS=4` на 16 ядрах это четыре хэша, до 256 МиБ.

## Generates
- киты графа `cmd/api` — как в скелете: конфиги в `kitConfigs`, модули `infraModules` и `platformModules`, пробы
  `healthkit.ProvideProbe(pgkit.Probe)` и `natskit.ProvideProbe("")`; кита вне таблицы в графе нет.
- зависимости кита графа (Postgres, NATS) поднимают boot-тест, smoke-стек и `make local-deps-up` (`scripts/tools/kits.sh`).
- generic-примитив — в golibinfra, не в сервис (CLAUDE.md § Стиль кода).
