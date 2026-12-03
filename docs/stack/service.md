---
id: stack.service
kind: service
name: service
status: draft
---

# Service — идентичность сервиса

## Identity
Сервис `backend`, module path `git.stit.tech/stit-core-app/backend` — бэкенд приложения stit-core-app: одного
кабинета, в котором смотрят и правят карты методов stit (пилот — Карта процесса-опыта).

Данные карт живут в базе сервиса: кабинет показывает их из неё, агент пользователя читает и правит их через API, а в
стратегию заказчика сервис пишет выгрузку в формате слоёв. В коде — платформа, домены `auth` и `user` и домены карт
КПО: `project` — проекты, форки стратегии в папке проектов, и папки карт; `xpm` — карта из `map.yaml`; `journal` —
журнал правок из `map.changes.yaml`; `comment` — ветки комментариев из `map.comments.yaml`; `exchange` — загрузка
карт из файлов форка и чтение карт по API. Правок карт по API, записи файлов карт и выгрузки в коде нет.

Приложение ставят на компьютер человека или на сервер. На сервере его открывают по домену с HTTPS или без домена,
через SSH. Какая копия карт главная — `persistence.md` § Engine.

- `project-slug`: `app` — каталог проекта приложения в strategy-репо (`docs/projects/app/`).
- `service-slug`: `backend`.
- `strategy-path`: `../strategy` — форк `stit-core-app/strategy` рядом с этим репо в корне проекта.

## Versioning
Semver `vX.Y.Z`: тег кода — цельный шаг этого репо, теги корня и стратегии (`app-vX.Y.Z`) с ним не
смешиваются. Версию и commit задают ldflags `-X main.version` / `-X main.commit` в `Dockerfile` и
`Dockerfile.migrate`, значения передаёт `make release`. `make build` собирает всё дерево без ldflags: версия — `dev`,
commit — `unknown`. На старте `cmd/api`, `cmd/migrate` и `cmd/seed-admin` пишут лог `starting` с полями `component`,
`version`, `commit`.

## Binaries
- `cmd/api` — runtime: HTTP API, дренаж outbox, подписчики NATS и джобы в одном процессе.
- `cmd/migrate` — миграции приложения и китов, init-контейнер перед `api`.
- `cmd/seed-admin` — разовая заводка учётной записи: адрес почты и пароль вводит человек при первом запуске. В образе
  `backend` — `/seed-admin`.

`make release` собирает два образа: `backend` — `/app` (`cmd/api`), `/seed-admin` и утилита слоя КПО, `backend-migrate`
— `/app` (`cmd/migrate`) и SQL миграций. База `backend` — distroless python3 (Debian 13, Python 3.13), `backend-migrate`
— distroless static; обе без shell, git и Chromium, процесс — не root; платформа — только linux/amd64. Путь
`<host>/<org>/backend{,-migrate}` выводится из `origin`, имя сервиса в хабе — `backend`.

Утилита слоя — копия `layer-tools/` из тега шаблона стратегии: в образе `/opt/layer-tools`, пакеты Python — по хэшам
`requirements.lock`. Сервис берёт утилиту из своего образа, код из папки проекта не запускает: новые правила слоя
приходят только новой копией и новым образом, правку карты через API проверяют те же правила, что и файлы карт. Пакет
`internal/platform/layertool` даёт вызов утилиты и сверку формата схем форка с `manifest.json` копии, их зовёт домен
`project`: сверку — при подключении проекта, проверку карты — перед загрузкой карты в базу. Проверка карты сначала
сверяет формат: номер формата другой или отпечаток схемы незнакомый — карта не загружается. Утилита читает снимок
форка во временной папке: обычные файлы, которые нужны проверке, без ссылок и в пределах размера.

Коммит в папке проекта делает человек или его агент. Сервис файлы карт читает и пишет (`persistence.md` § Engine):
git и хуки проекта он не запускает, коммита из кабинета нет, git в образе не нужен. Порядок для сервера
решат отдельно.

Решено для образов установки, в коде этого нет: образы — в GHCR, linux/amd64 и linux/arm64; `make release` отправляет
их только в registry хоста `origin` и только под linux/amd64 — бэклог `ghcr-images`, публикация — отдельным решением.
Печать PDF (Chromium) — вместе с функцией PDF, бэклог `layer-pdf`.

## Generates
- `go.mod`: `module git.stit.tech/stit-core-app/backend`, тот же путь в импортах `*.go` и `.mockery.yml`.
- README-шапка: имя `backend`, роль сервиса в stit-core-app, ссылки на strategy `../strategy/docs/projects/app/`.
- ldflags `-X main.version` / `-X main.commit` в `Dockerfile` и `Dockerfile.migrate` — как в скелете.
- лог `starting` с `component`/`version`/`commit` в `cmd/api`, `cmd/migrate` и `cmd/seed-admin` — как в скелете.
