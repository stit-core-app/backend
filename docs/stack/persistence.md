---
id: stack.persistence
kind: persistence
name: persistence
status: draft
---

# Persistence — хранилище

## Engine
Postgres 17 (образ хаба) через pgx/v5, запросы — sqlc. PK — uuid, таблицы — snake_case во множественном числе,
оптимистичная блокировка — колонка `version`.

Решено, какая копия карт главная:
- **на компьютере** — файлы стратегии заказчика: базу собирают из них, правки возвращаются в файлы. Бэкапа базы нет:
  карты потерянной базы собирают из стратегии;
- **на сервере** — база, в стратегию уходит выгрузка, а копия базы лежит на другой машине. Если сервер сломается,
  правки после последней копии, которых нет в выгрузке, пропадут.

В коде доменов карт нет, загрузка и выгрузка — план. Из стратегии собираются только карты. Учётную запись, сессии,
журнал аудита, счётчики антибрутфорса и outbox она не восстанавливает: на компьютере они пропадают вместе с базой, и
учётную запись снова заводит `seed-admin`.

## Migration strategy
golang-migrate, парные `up`/`down` с непрерывной нумерацией в `migrations/`, SQL запросов — `queries/` доменов.
`cmd/migrate` — init-контейнер перед `api`: сначала источники китов, затем миграции приложения, у каждого
источника своя таблица версий. Миграции доменов идентичности шаблона остаются (`.template/identity`).

Таблицы `verification` (`password_resets`, `email_verifications`) создаёт та же миграция `0001_users`, что и `users`.
Снимать их вместе с доменом — новой миграцией: `DROP` — миграция с эффектом, ей нужны строка `-- infra-handoff:` и
INFRA-HANDOFF.

## Kit-owned tables
Схему держат киты, `migrations/` их не создаёт: `outbox_user`, `outbox_verification` (outboxkit
`TableMigrations` доменов-источников), `audit_log` (auditkit), `bruteforce_attempts` (bruteforcekit),
`authn_sessions` и `authn_session_tokens` (authnkit/session). Источники — `pgstore.Migrations` китов в
`cmd/migrate/sources`.

Решено: события outbox хранятся всегда (`OUTBOX_RETENTION_MONTHS=0`, дефолт кита), партиции не удаляются. База и её
копия на сервере растут, насколько — не измерено. Журнал аудита хранится 30 дней (`AUDIT_RETENTION_DAYS=30`), старые
записи удаляет джоб.

## Connection pool
Дефолты pgkit: `PG_MAX_CONNS=10`, `PG_CONNECT_TIMEOUT=10s`, `PG_STATEMENT_TIMEOUT=30s`, `PG_LOCK_TIMEOUT=5s`,
`PG_IDLE_IN_TX_SESSION_TIMEOUT=60s`; метрики пула `pg_pool_*` — через telemetry. Реплики чтения нет.

## Generates
- pgkit pool и transactor в fx (`pgkit.Module`, `pgkit.NewPoolConfig`, `pgkit.NewReplicaConfig`) — как в скелете.
- `sqlc.yaml` — каркас скелета; блоки доменов приложения добавляет `scaffold` (вариант domain).
- `cmd/migrate`: источники китов из `cmd/migrate/sources`, затем `migrations/` приложения — как в скелете.
