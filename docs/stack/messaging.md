---
id: stack.messaging
kind: messaging
name: messaging
status: draft
---

# Messaging — события и шина

## Published subjects
Через outbox публикуют домены идентичности шаблона:
- `user` — `user.events.registered.v2`, `user.events.updated`, `user.events.deleted`;
- `verification` — `verification.events.email_verification_requested.v2`,
  `verification.events.password_reset_requested.v3`.

Потребители — свои домены; других сервисов у приложения нет, cross-service контрактов нет. События доменов карт заводит
`scaffold` (вариант event) по артефактам strategy.

## Consumed subjects
Домен `verification` (`internal/domain/verification/delivery/nats/`), durable-подписчики JetStream:
- `user.events.registered.v2` — durable `verification-user-registered-v2`;
- `verification.events.password_reset_requested.v3` — durable `verification-password-reset-requested`.

Обработчики идемпотентны по правилу `events-and-messaging`: доставка — at-least-once.

## Delivery semantics
At-least-once: JetStream PubAck и дедуп по `Nats-Msg-Id`; outbox-drain на домен, `OUTBOX_PUBLISH_MODE=batch`
(дефолт кита). Отравленное сообщение: outbox — `OUTBOX_MAX_ATTEMPTS=25` → dead; подписчик — `NATS_JS_MAX_DELIVER` →
Term. Breaking-правка события — новый subject с версией, старый живёт, пока его слушают.

## Generates
- outbox доменов `user` и `verification`: `infra/outbox/outbox.go` (`OutboxFor` + `TableMigrations`), источники в
  `cmd/migrate`, стримы `NATS_JS_STREAM_NAMES=user,verification` — как в скелете.
- durable-подписчики `verification` в его fx-модуле — как в скелете.
- платформа событий `internal/platform/events` (`.template/events`) остаётся в графе.
