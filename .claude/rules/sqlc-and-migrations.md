---
name: sqlc-and-migrations
description: Инварианты миграций и sqlc. Грузится при работе с migrations/ или infra/postgres/. Процедура добавления — skill scaffold (вариант migration/domain).
paths:
  - "migrations/**"
  - "internal/domain/*/infra/postgres/**"
  - "sqlc.yaml"
---

# Миграции и sqlc

Процедура генерации — skill `scaffold` (`references/migration.md`, `references/domain.md`). Здесь —
обязательные инварианты.

## Миграции

- Парные файлы `migrations/NNNN_name.up.sql` и `NNNN_name.down.sql` с непрерывной нумерацией от
  `0001` (`scripts/tools/migrations-check.sh` в `make check`). Каждая миграция обратима через `down`
  и проверяется лесенкой `testkit.MigrationLadder` (`up → down → up` и откат до нуля в
  `cmd/migrate/migrate_test.go`); миграции только данных используют `-- noop` с WHY-комментарием.
- Миграция с эффектом выкатки (`DROP`, `TRUNCATE`, `ALTER … TYPE`, `RENAME`, `DELETE`/`UPDATE`/`INSERT`
  по существующим таблицам, `DO`/`CALL`, долгий lock `SET NOT NULL` или индекс без `CONCURRENTLY`,
  `CREATE EXTENSION`) обязана содержать комментарий `-- infra-handoff: <действие>` в `up` и блок
  `/infra-handoff` (rule `infra-impact`).
- Уже выпущенную миграцию не редактировать — только новая пара файлов. После любых правок схемы или
  запросов запускай `make gen`.

## sqlc и репозиторий

- Запросы живут в `internal/domain/<name>/infra/postgres/queries/<file>.sql` с обязательной
  аннотацией `-- name: <Method> :<one|many|exec|execrows>`; сгенерированный пакет `infra/postgres/db/`
  руками не правится. Создание записи именуется `Insert<Entity>` (не `Create*`).
- Маппинг ошибок в `repository.go`: `pgkit.IsNoRows` и невалидный UUID в ключе чтения → доменный
  sentinel `ErrNotFound`; невалидный UUID в параметре записи или сбой БД/контекста → обёрнутая ошибка
  `fmt.Errorf` с `%w`. Повторяющийся маппинг строки выносится в `rowToEntity`.

## Конвенции PostgreSQL

- Первичные ключи — `uuid`; таблицы (множественное число) и колонки — `snake_case`.
- Политика удаления выбирается явно: status-based soft-delete с частичным уникальным индексом
  (`WHERE status != 'deleted'`, идемпотентный `:execrows`) там, где нужен аудит-след, иначе — hard
  delete без теневых колонок `deleted_at`.
- Конкурентная запись защищается оптимистичной блокировкой `WHERE id = $1 AND version = $2`
  (`0` строк → `ErrConcurrentUpdate`). Одноразовое погашение токена выполняется первым в транзакции
  атомарным `UPDATE … SET used_at = NOW() WHERE … AND used_at IS NULL` (при гашении соседних ссылок
  пользователя — одним оператором, чтобы исключить взаимную блокировку строк).
- Схему kit-таблиц (`outbox_<domain>`, `audit_log`, `bruteforce_attempts`, `authn_sessions`) ведут
  источники `golibinfra` в `cmd/migrate/sources`; в `migrations/` их `CREATE TABLE` не дублируется.
