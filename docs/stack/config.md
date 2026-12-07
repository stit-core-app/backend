---
id: stack.config
kind: config
name: config
status: stable
---

# Config — конфигурация и секреты

Материализованная таблица env сервиса и release-checklist. Конфиг = app-сторона (`internal/platform/config`:
структура `App`, `config.Load`) + golibinfra-сторона (envconfig-теги kit-структур, `<kit>.NewConfig`). Набор env —
шаблонный: киты и домены те же, что в скелете. Новый `envconfig:"..."` дописывается сюда тем же коммитом.

## Required env
Без строки таблицы сервис не стартует. Исключений два: `JWT_AUDIENCE` не обязателен в `APP_ENV=dev`, а
`NATS_JS_STREAM_NAMES` — если нужные стримы уже есть на шине. Метка `required` стоит только у `APP_ENV`, `PG_DSN` и
`JWT_SECRET`. Остальные строки проверяют киты и `config.Guard` при старте, поэтому `TestEnvExampleHasRequired` (он
ищет только эту метку) их не видит.

| Env | Тип | Назначение | Где живёт |
|---|---|---|---|
| `APP_ENV` | string | среда: `dev`; вне dev — проверки `config.Guard` | `internal/platform/config` |
| `PG_DSN` | string, sensitive | подключение к Postgres | `pgkit` |
| `JWT_SECRET` | string от 32 байт, sensitive | ключ подписи access-JWT | `authnkit` |
| `JWT_AUDIENCE` | список | `aud` access-токенов, обязателен вне dev; решено: `backend` | `authnkit` |
| `HTTP_CORS_ORIGINS` | список адресов | адреса кабинета, как в заголовке `Origin` его страницы; `*` и `null` адресами не считаются. Что по ним проверяется — `auth.md` § Authn | `httpkit` |
| `NATS_JETSTREAM_ENABLED` | bool, нужен `true` | JetStream по умолчанию выключен (`false`), тогда проверка outbox роняет старт: `ErrJetStreamDisabled` | `natskit` |
| `NATS_JS_STREAM_NAMES` | список | стримы доменов, которые публикуют события: `user`. Если таких стримов нет и на самой шине, старт падает: «no stream covers subjects» | `natskit` |
| `AUDIT_RETENTION_DAYS` | целое, 1–36500 | сколько дней хранить журнал аудита; значения по умолчанию нет. Решено: `30`, журнал хранится месяц | `auditkit/pgstore` |
| `OTEL_SDK_DISABLED=true` или `OTEL_SERVICE_NAME` | bool или string | телеметрия включена по умолчанию и без имени сервиса не стартует: без коллектора её выключают, с ним задают имя | `telemetry` |

Значения задаёт установка, репо `stit-core-app/infra`: `JWT_SECRET`, `AUDIT_RETENTION_DAYS` и пароль базы, из которого
собирается `PG_DSN`, — в её `.env`, остальное — в compose. На компьютере она запускает сервис с `APP_ENV=prod`:
почтового сервера и dev-заглушки писем у сервиса нет.

## Optional env
### HTTP
| Env | Default | Назначение |
|---|---|---|
| `HTTP_ADDR` | `:8080` | адрес API в контейнере |
| `HTTP_DOCS_ENABLED` | `false` | `true` открывает без входа `/docs`, `/openapi.*` и `/schemas`; вне dev сервис с ней не стартует |
| `HTTP_TRUST_PROXY_HOPS` | `0` | сколько доверенных прокси перед сервисом. Решено: `1` — перед ним один Traefik; лишний прокси в счёте даёт клиенту подделать свой IP |
| `HTTP_AUTH_RATE_LIMIT_RPS`, `HTTP_AUTH_RATE_LIMIT_BURST` | 5 и 10 | лимит клиента на `/api/auth/*` |
| `HTTP_SHUTDOWN_DRAIN_DELAY`, `HTTP_SHUTDOWN_TIMEOUT` | `0s`, `10s` | остановка HTTP |

### Postgres
| Env | Default | Назначение |
|---|---|---|
| `PG_MAX_CONNS` | `10` | размер пула |
| `PG_CONNECT_TIMEOUT` | `10s` | ожидание соединения, и при старте |
| `PG_STATEMENT_TIMEOUT`, `PG_LOCK_TIMEOUT` | `30s`, `5s` | таймауты запросов |
| `PG_IDLE_IN_TX_SESSION_TIMEOUT` | `60s` | простой открытой транзакции |
| `PG_MIGRATE_TIMEOUT` | `2m` | бюджет `cmd/migrate` |

### NATS и outbox
| Env | Default | Назначение |
|---|---|---|
| `NATS_URL` | `nats://localhost:4222` | адрес шины |
| `NATS_DRAIN_TIMEOUT` | `10s` | дренаж подписок при остановке |
| `NATS_MAX_RECONNECTS` | `-1` | попыток переподключения; `-1` — без предела |
| `NATS_JS_MAX_DELIVER` | `21` | доставок сообщения подписчику, затем Term |
| `OUTBOX_INTERVAL`, `OUTBOX_PUBLISH_MODE`, `OUTBOX_MAX_ATTEMPTS` | `1s`, `batch`, `25` | дренаж outbox |
| `OUTBOX_RETENTION_MONTHS` | `0` | сколько месяцев хранить партиции outbox; `0` — не удалять. Решено: `0`, события хранятся всегда, рост базы не измерен |

### Auth
| Env | Default | Назначение |
|---|---|---|
| `JWT_ACCESS_TTL`, `JWT_LEEWAY` | `15m`, `60s` | срок access-токена и запас к нему |
| `JWT_ISSUER` | пусто | `iss` access-токенов |
| `COOKIE_SECURE` | `true` | `Secure` у cookie сессии; `false` — только в dev |
| `SESSION_IDLE_TTL`, `SESSION_ABSOLUTE_TTL` | `168h`, `720h` | вход живёт 7 дней без обновления и не дольше 30 |
| `SESSION_RETRY_WINDOW` | `30s` | окно повтора refresh; решено: `30s` |
| `SESSION_CLEANUP_INTERVAL` | `1h` | очистка истёкших сессий |
| `ARGON2_MEMORY_KIB`, `ARGON2_TIME`, `ARGON2_THREADS` | `65536`, `3`, `4` | цена хэша пароля |
| `BRUTEFORCE_MAX_FAILURES`, `BRUTEFORCE_LOCK_DURATION` | `5`, `15m` | неудач пары «субъект и адрес» до блокировки и её длительность |
| `BRUTEFORCE_SUBJECT_MAX_FAILURES`, `BRUTEFORCE_SUBJECT_LOCK_DURATION` | `20`, `1m` | то же для субъекта по всем адресам |
| `BRUTEFORCE_CLEANUP_INTERVAL` | `5m` | очистка счётчиков |
| `SEED_ADMIN_EMAIL`, `SEED_ADMIN_PASSWORD`, `SEED_ADMIN_NAME` | —, —, `Admin` | `cmd/seed-admin`: учётная запись установки; без первых двух команда завершается с ошибкой |

### Log и telemetry
| Env | Default | Назначение |
|---|---|---|
| `LOG_FORMAT`, `LOG_LEVEL` | `json`, `info` | формат и уровень логов |
| `LOG_SILENT` | `false` | `true` — логи не идут в stdout |
| `LOG_REDACT_DISABLED` | `false` | маскирование; `true` — только в dev |

### Карты
| Env | Default | Назначение |
|---|---|---|
| `PROJECTS_DIR` | пусто | папка проектов: форки стратегии заказчиков, абсолютный путь; сервис читает её и пишет в папки карт `map.yaml`, `map.changes.yaml`, `map.comments.yaml`, `map.findings.yaml` и `map.md`, ссылки внутри неё раскрывает только относительные. Пусто — сервис стартует, подключение проекта и загрузка карт отвечают 503, а карты в базе читаются. Путь не абсолютный, не раскрывается или это корень файловой системы — старт падает, как и без утилиты слоя в образе. Задаёт установка |
| `MAP_FILES_CATCHUP_INTERVAL` | `5m` | как часто сервис сам находит отставшие файлы карт и дописывает их; первый раз — на старте (`persistence.md` § Engine): отставшие файлы догоняют базу за несколько минут, а пока папка недоступна, лог не забит повторами. Не больше нуля — старт падает |
| `APP_DATA_DIR` | пусто | папка данных приложения, абсолютный путь: в `projects/<организация>/` сервис держит встроенные проекты — кладёт туда файлы карт описи образа `/opt/builtin`, которых нет в базе, и схемы слоя утилиты, а лежащие файлы карт не трогает; правки их карт пишет туда же. Пусто — встроенных проектов и карты по умолчанию нет, остальное работает. Путь не абсолютный или опись образа не по форме — старт падает; папку не создать — встроенных проектов нет, причина — в логе джоба `exchange.builtin_project`. Задаёт установка |

Полный список — envconfig-теги китов в графе `cmd/api` (`docs/stack/dependencies.md`).

## Secrets
| Env | Тип | Назначение |
|---|---|---|
| `PG_DSN` | DSN с паролем | доступ к базе |
| `JWT_SECRET` | случайная строка ≥ 32 байт | подпись access-JWT |
| `JWT_PREVIOUS_SECRET` | как `JWT_SECRET` | прежний ключ на время ротации; в compose установки его нет |
| `SEED_ADMIN_PASSWORD` | пароль | вход `cmd/seed-admin`: человек вводит пароль, когда заводит учётную запись |

В git значений нет. На компьютере `JWT_SECRET` и пароль базы создаёт сама установка и хранит в своём `.env` (права
600). Решено: пароль учётной записи в файлах не хранится. Установка передаёт `SEED_ADMIN_PASSWORD` только окружением
запуска `cmd/seed-admin`, в базе остаётся хэш. Где хранится вход агента — `auth.md` § Authn.

## Validation
Fail-fast до приёма запросов:
- обязательные env с меткой `required`, формат длительностей и чисел — `envconfig` китов и `config.Load`;
- остальные условия старта из Required env — проверки китов: срок аудита (`auditkit`), JetStream и стримы (`natskit`,
  `outboxkit`), имя сервиса у включённой телеметрии (`telemetry`), хотя бы один адрес в `HTTP_CORS_ORIGINS` (`httpkit`).

Вне `APP_ENV=dev` `config.Guard` по группе `config.ProvideUnsafe` не пускает cookie без `Secure`, логи без
маскирования, открытую документацию API (`HTTP_DOCS_ENABLED`), access-токены без `JWT_AUDIENCE` и ключ подписи из
примеров окружения.

### Release-checklist
- новые `envconfig` дописаны в таблицы выше и в `.env.example`;
- sensitive-ключи проброшены установкой в окружение контейнера;
- обязательный env или секрет добавился — INFRA-HANDOFF в `.claude/plans/handoff.md`.

## Generates
- `internal/platform/config` (структура `App`, `config.Load`, `config.Guard`) — как в скелете.
- `.env.example` — по таблицам выше; все строки Required env остаются, и те, у которых нет метки `required`.
- seed INFRA-HANDOFF: required env — `APP_ENV`, `PG_DSN`, `JWT_SECRET`, `HTTP_CORS_ORIGINS`,
  `NATS_JETSTREAM_ENABLED=true`, `NATS_JS_STREAM_NAMES`, `AUDIT_RETENTION_DAYS=30`, `OTEL_SDK_DISABLED=true` (или
  `OTEL_SERVICE_NAME`), вне dev — `JWT_AUDIENCE=backend`; за Traefik — `HTTP_TRUST_PROXY_HOPS=1`; секреты — из таблицы
  выше.
