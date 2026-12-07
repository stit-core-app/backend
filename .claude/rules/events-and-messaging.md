---
name: events-and-messaging
description: Outbox-события, in-domain NATS-subscribers и background jobs — единый набор инвариантов. Отдельного worker-процесса нет. Terse; «как и почему» — docs/reference/architecture.md § События и messaging. Грузится при правке events.go, delivery/nats/ или infra/outbox/.
paths:
  - "internal/domain/*/events.go"
  - "internal/domain/*/delivery/nats/**"
  - "internal/domain/*/infra/outbox/**"
---

# События и messaging

Обоснование — `docs/reference/architecture.md` § События и messaging. Здесь — инварианты для кода.

## Outbox (публикация на домен)

- Запись события в БД идёт в одной транзакции с изменением агрегата:
  `tx.WithTx(ctx, func(txCtx) { repo.X(txCtx); events.Publish(txCtx, subject, payload) })`. Прямая
  публикация в NATS из `usecase` в обход outbox запрещена (`natskit` в домене видит только
  `delivery/nats`, archtest `TestDomainPackages`).
- Каждый домен-публикатор заводит `internal/domain/<d>/infra/outbox/outbox.go`
  (`const Table = "outbox_<d>"`, `var Migrations = outboxpg.TableMigrations(Table)`,
  `var Providers = events.OutboxFor("<d>", Table)`), включает `Providers` в свой `module/module.go`
  (`fx.Private`) и регистрирует `Migrations` в `cmd/migrate/sources` (в `migrations/` таблицу не
  дублировать). Дренаж требует `NATS_JETSTREAM_ENABLED=true` и стрим в `NATS_JS_STREAM_NAMES`.
- Subject `<domain>.events.<event>` — неэкспортируемая константа `subject<Event>` в `events.go`
  источника; первая версия — без `.v1` (`TestSubjectVersions`), ломающая смена схемы — `.v2`.
- Payload в `events.go` (`<Aggregate><PastEvent>`) — поля без json-тегов, время `At time.Time`,
  только идентификаторы и булевы/числовые факты без секретов, токенов и PII (`TestRootTypes`).

## Subscribers (`delivery/nats/`)

- Durable-консьюмеры JetStream регистрируются в `module/module.go` потребителя через
  `natskit.SubscribeOnStart` + `natskit.SubscribeStreamJSON` (один durable — ровно один subject-фильтр;
  ошибка подписки или выключенный JetStream роняет старт, в `OnStop` подписка дренится до зависимостей).
- Консьюмер объявляет локальный DTO в `delivery/nats/dto.go` (импорт домена-источника запрещён) и
  обязательно имеет `delivery/nats/contract_test.go`, доставляющий реальное JSON-событие из `usecase`
  поставщика подпискам `Register` (`TestSubscriptionsHaveContractTest`).
- **Идемпотентность на уровне схемы обязательна** (доставка at-least-once): уникальный индекс /
  `ON CONFLICT` / `UPDATE … WHERE status = 'pending'` или ключ идемпотентности события. Внешний
  эффект (письмо, вебхук) фиксируется отдельной отметкой (`sent_at`) после выполнения, чтобы сбой
  повторил отправку при redelivery, а погашенная запись не открывала эффект заново (образцы —
  `verification.IssueEmailVerification` и `IssuePasswordReset`; повторные доставки покрываются
  юнит-тестом). После `NATS_JS_MAX_DELIVER` сообщение терминируется с `ERROR` «jetstream message dead».
- Обработчик быстрый; тяжёлые пакетные операции выносятся в фоновый job или отдельный метод usecase.

## Background jobs и kit-таблицы

- Периодические задачи без события регистрируются через `timerkit.ProvideJob` в модуле домена и
  вызывают тестируемый метод `usecase` (`<домен>.<что>`, время — `clockkit.Clock`).
- Таблицы китов (`audit_log`, `bruteforce_attempts`, `outbox_<d>`, `authn_sessions`) мигрируются и
  очищаются самими модулями `golibinfra` (`cmd/migrate/sources`); свои миграции и cleanup-джобы
  поверх них не заводятся.
