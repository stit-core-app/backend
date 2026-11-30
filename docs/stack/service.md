---
id: stack.service
kind: service
name: service
status: draft
---

# Service — идентичность сервиса

## Identity
Сервис `backend`, module path `git.stit.tech/stit-core-app/backend` — бэкенд приложения stit-core-app: одного
кабинета, в котором смотрят и правят карты методов stit (пилот — Карта процесса-опыта). Данные карт живут в
базе сервиса: кабинет показывает их из неё, агент читает и правит через API, а в стратегию заказчика сервис
пишет выгрузку в формате слоёв.

- `project-slug`: `xpm-app` — каталог проекта приложения в strategy-репо (`docs/projects/xpm-app/`).
- `service-slug`: `backend`.
- `strategy-path`: `../strategy` — форк `stit-core-app/strategy` рядом с этим репо в корне проекта.

## Versioning
Semver `vX.Y.Z`: тег кода — цельный шаг этого репо, теги корня и стратегии (`app-vX.Y.Z`) с ним не
смешиваются. Версия и commit попадают в бинарь ldflags `-X main.version` / `-X main.commit` (`make build`,
`make release`); на старте `cmd/api` пишет лог `starting` с полями `component`, `version`, `commit`.

## Binaries
- `cmd/api` — runtime: HTTP API, дренаж outbox, подписчики NATS и джобы в одном процессе.
- `cmd/migrate` — миграции приложения и китов, init-контейнер перед `api`.
- `cmd/seed-admin` — разовая заводка учётной записи администратора (логин и пароль задаёт установка).

Образы `api` и `migrate` собирает `make release`: путь `<host>/<org>/backend{,-migrate}` выводится из `origin`
(`git.stit.tech/stit-core-app/backend`), имя сервиса в хабе — `backend`. Публикация образов для установки у
человека (GHCR, amd64 и arm64 — вариант А инфраструктуры) — отдельный выпуск инфры, `make release` её не делает.

## Generates
- `go.mod`: `module git.stit.tech/stit-core-app/backend`, тот же путь в импортах `*.go` и `.mockery.yml`.
- README-шапка: имя `backend`, роль сервиса в stit-core-app, ссылки на strategy `../strategy/docs/projects/xpm-app/`.
- ldflags `-X main.version` / `-X main.commit` в `make build` и `make release` — как в скелете.
- лог `starting` с `component`/`version`/`commit` в `cmd/api` — как в скелете.
