---
id: stack.messaging
kind: messaging
name: messaging
status: draft
---

# Messaging — события и шина

## Published subjects
Через outbox публикует домен идентичности шаблона `user`: `user.events.registered.v2`, `user.events.updated`,
`user.events.deleted`. Подписчиков у них нет: других сервисов у приложения нет, cross-service контрактов нет.
`user.events.registered.v2` уходит вместе с регистрацией — шаг плана `close-registration`. События доменов карт
заводит `scaffold` (вариант event) по артефактам strategy.

## Consumed subjects
Подписчиков в сервисе нет. Подписку на событие заводит `scaffold` (вариант event); обработчики идемпотентны по правилу
`events-and-messaging`: доставка — at-least-once.

## Delivery semantics
JetStream обязателен: `NATS_JETSTREAM_ENABLED=true` (по умолчанию `false`) и стрим каждого домена-публикатора. Без
JetStream проверка outbox роняет старт (`ErrJetStreamDisabled`), без стрима старт падает с «no stream covers
subjects».

At-least-once: JetStream PubAck и дедуп по `Nats-Msg-Id`; outbox-drain на домен, `OUTBOX_PUBLISH_MODE=batch`
(дефолт кита). Отравленное сообщение: outbox — `OUTBOX_MAX_ATTEMPTS=25` → dead, сбой шины целиком попыток не тратит;
подписчик — `NATS_JS_MAX_DELIVER=21` → Term. Breaking-правка события — новый subject с версией, старый живёт, пока его
слушают.

## Generates
- outbox домена `user`: `infra/outbox/outbox.go` (`OutboxFor` + `TableMigrations`), источник в `cmd/migrate`,
  `NATS_JETSTREAM_ENABLED=true` и стрим `NATS_JS_STREAM_NAMES=user` — как в скелете.
- платформа событий `internal/platform/events` (`.template/events`) остаётся в графе.
