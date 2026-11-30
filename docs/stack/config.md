---
id: stack.config
kind: config
name: config
status: draft
---

# Config — конфигурация и секреты

Материализованная таблица env сервиса и release-checklist. Конфиг = app-сторона (`internal/platform/config`:
структура `App`, `config.Load`) + golibinfra-сторона (envconfig-теги kit-структур, `<kit>.NewConfig`). Набор env —
шаблонный: киты и домены те же, что в скелете. Новый `envconfig:"..."` дописывается сюда тем же коммитом.

## Required env
| Env | Тип | Назначение | Где живёт |
|---|---|---|---|
| `APP_ENV` | string | среда: `dev`, вне dev — проверки `config.Guard` | `.env` установки |
| `PG_DSN` | string, sensitive | подключение к Postgres | `.env` установки |
| `JWT_SECRET` | string, sensitive | ключ подписи access-JWT | `.env` установки |
| `HTTP_CORS_ORIGINS` | список адресов | `Origin` кабинета: изменяющий запрос и вход с cookie — только с него | `.env` установки |
| `NATS_JS_STREAM_NAMES` | список | стримы `user,verification`: без них старт падает — «no stream covers subjects» | `.env` установки |

Вне `APP_ENV=dev` обязателен ещё `JWT_AUDIENCE` — `aud` access-токенов.

## Optional env
### App
| Env | Default | Назначение |
|---|---|---|
| `PASSWORD_RESET_MAIL_PAUSE` | `5m` | пауза между письмами сброса пароля |

### HTTP
| Env | Default | Назначение |
|---|---|---|
| `HTTP_ADDR` | `:8080` | адрес API в контейнере |
| `HTTP_DOCS_ENABLED` | `false` | страница `/docs`; вне dev не включается |
| `HTTP_TRUST_PROXY_HOPS` | `0` | сколько доверенных прокси перед сервисом |
| `HTTP_AUTH_RATE_LIMIT_RPS`, `HTTP_AUTH_RATE_LIMIT_BURST` | 5 и 10 | лимит клиента на `/api/auth/*` |
| `HTTP_SHUTDOWN_DRAIN_DELAY`, `HTTP_SHUTDOWN_TIMEOUT` | `0s`, `10s` | остановка HTTP |

### Postgres
| Env | Default | Назначение |
|---|---|---|
| `PG_MAX_CONNS` | `10` | размер пула |
| `PG_STATEMENT_TIMEOUT`, `PG_LOCK_TIMEOUT` | `30s`, `5s` | таймауты запросов |
| `PG_MIGRATE_TIMEOUT` | `2m` | бюджет `cmd/migrate` |

### NATS и outbox
| Env | Default | Назначение |
|---|---|---|
| `NATS_URL` | `nats://localhost:4222` | адрес шины |
| `NATS_DRAIN_TIMEOUT` | `10s` | дренаж подписок при остановке |
| `OUTBOX_INTERVAL`, `OUTBOX_PUBLISH_MODE`, `OUTBOX_MAX_ATTEMPTS` | `1s`, `batch`, `25` | дренаж outbox |

### Auth
| Env | Default | Назначение |
|---|---|---|
| `JWT_ACCESS_TTL`, `JWT_LEEWAY` | `15m`, `60s` | окно access-токена |
| `JWT_AUDIENCE`, `JWT_ISSUER` | пусто | `aud` и `iss` access-токенов |
| `COOKIE_SECURE` | `true` | `Secure` у cookie сессии; `false` — только в dev |
| `SESSION_IDLE_TTL`, `SESSION_ABSOLUTE_TTL` | `168h`, `720h` | жизнь сессии |
| `SESSION_RETRY_WINDOW` | `30s` | окно повтора refresh |
| `ARGON2_MEMORY_KIB`, `ARGON2_TIME`, `ARGON2_THREADS` | `65536`, `3`, `4` | цена хэша пароля |
| `BRUTEFORCE_MAX_FAILURES`, `BRUTEFORCE_LOCK_DURATION` | `5`, `15m` | неудач пары «субъект и адрес» до блокировки и её длительность |
| `SEED_ADMIN_EMAIL`, `SEED_ADMIN_PASSWORD`, `SEED_ADMIN_NAME` | —, —, `Admin` | `cmd/seed-admin`: учётная запись установки |

### Log и telemetry
| Env | Default | Назначение |
|---|---|---|
| `LOG_FORMAT`, `LOG_LEVEL` | `json`, `info` | формат и уровень логов |
| `LOG_REDACT_DISABLED` | `false` | маскирование; `true` — только в dev |
| `OTEL_SDK_DISABLED` | `false` | без коллектора OTLP — `true` |

Полный список — envconfig-теги китов в графе `cmd/api` (`docs/stack/dependencies.md`).

## Secrets
| Env | Тип | Назначение |
|---|---|---|
| `PG_DSN` | DSN с паролем | доступ к базе |
| `JWT_SECRET` | случайная строка ≥ 32 байт | подпись access-JWT |
| `JWT_PREVIOUS_SECRET` | как `JWT_SECRET` | прежний ключ на время ротации |
| `SEED_ADMIN_PASSWORD` | пароль | учётная запись установки, задаёт человек при первом запуске |

Значения создаёт и хранит установка (`.env` с правами 600), в git их нет.

## Validation
Fail-fast при сборке графа: обязательные env, формат длительностей и чисел — `envconfig` китов и `config.Load`.
Вне `APP_ENV=dev` `config.Guard` по группе `config.ProvideUnsafe` не пускает cookie без `Secure`, логи без
маскирования, `/docs`, access-токены без `JWT_AUDIENCE` и ключ подписи из примеров окружения; dev-заглушка писем
(`verification/infra/logmail`) вне dev не стартует.

### Release-checklist
- новые `envconfig` дописаны в таблицы выше и в `.env.example`;
- sensitive-ключи проброшены установкой в окружение контейнера;
- обязательный env или секрет добавился — INFRA-HANDOFF в `.claude/plans/handoff.md`.

## Generates
- `internal/platform/config` (структура `App`, `config.Load`, `config.Guard`) — как в скелете.
- `.env.example` — по таблицам выше.
- seed INFRA-HANDOFF: required env (`APP_ENV`, `PG_DSN`, `JWT_SECRET`, `HTTP_CORS_ORIGINS`,
  `NATS_JS_STREAM_NAMES`, вне dev `JWT_AUDIENCE`) и секреты из таблицы
  выше.
