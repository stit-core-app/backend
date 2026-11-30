---
id: stack.persistence
kind: persistence
name: persistence
status: stable
---

# Persistence — хранилище

## Engine
Postgres 17 (образ хаба) через pgx/v5, запросы — sqlc. PK — uuid, таблицы — snake_case во множественном числе,
оптимистичная блокировка — колонка `version`. База — рабочая копия установки: карты методов собираются в неё из
выгрузки слоёв в стратегии заказчика и пишутся обратно в файлы, поэтому потерянную базу собирают из стратегии.

## Migration strategy
golang-migrate, парные `up`/`down` с непрерывной нумерацией в `migrations/`, SQL запросов — `queries/` доменов.
`cmd/migrate` — init-контейнер перед `api`: сначала источники китов, затем миграции приложения, у каждого
источника своя таблица версий. Миграции доменов идентичности шаблона остаются (`.template/identity`).

## Kit-owned tables
Схему держат киты, `migrations/` их не создаёт: `outbox_user`, `outbox_verification` (outboxkit
`TableMigrations` доменов-источников), `audit_log` (auditkit), `bruteforce_*` (bruteforcekit), `authn_sessions`
(authnkit/session). Источники — `pgstore.Migrations` китов в `cmd/migrate/sources`.

## Connection pool
Дефолты pgkit: `PG_MAX_CONNS=10`, `PG_CONNECT_TIMEOUT=10s`, `PG_STATEMENT_TIMEOUT=30s`, `PG_LOCK_TIMEOUT=5s`,
`PG_IDLE_IN_TX_SESSION_TIMEOUT=60s`; метрики пула `pg_pool_*` — через telemetry. Реплики чтения нет.

## Generates
- pgkit pool и transactor в fx (`pgkit.Module`, `pgkit.NewPoolConfig`, `pgkit.NewReplicaConfig`) — как в скелете.
- `sqlc.yaml` — каркас скелета; блоки доменов приложения добавляет `scaffold` (вариант domain).
- `cmd/migrate`: источники китов из `cmd/migrate/sources`, затем `migrations/` приложения — как в скелете.
