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

План: данные карт живут в базе сервиса, кабинет показывает их из неё, агент пользователя читает и правит через API, а
в стратегию заказчика сервис пишет выгрузку в формате слоёв. В коде этого нет: в нём платформа и домены `auth`, `user`
и `verification`. Домены карт добавит шаг плана `onboarding`.

Приложение ставят на компьютер человека или на сервер. На сервере его открывают по домену с HTTPS или без домена,
через SSH. Какая копия карт главная — `persistence.md` § Engine.

- `project-slug`: `xpm-app` — каталог проекта приложения в strategy-репо (`docs/projects/xpm-app/`).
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
- `cmd/seed-admin` — разовая заводка учётной записи: адрес почты и пароль вводит человек при первом запуске. Решено
  выпускать её в образе `backend`, в коде этого нет: в образы она не входит.

`make release` собирает два образа, в каждом один бинарь `/app`: `backend` (`cmd/api`) и `backend-migrate`
(`cmd/migrate`). База — distroless, без shell, Python, git и Chromium; платформа — только linux/amd64. Путь
`<host>/<org>/backend{,-migrate}` выводится из `origin`, имя сервиса в хабе — `backend`.

Решено для образов установки, в коде этого нет:
- образы — в GHCR, linux/amd64 и linux/arm64. `make release` отправляет их только в registry хоста `origin` и только
  под linux/amd64 — бэклог `ghcr-images`; публикация — отдельным решением;
- в образ бэкенда входит `cmd/seed-admin` — бэклог `seed-admin-image`;
- в образ бэкенда входят утилиты слоя и печать PDF: Python, git и Chromium. С ними образ — не distroless, бэклог
  `layer-tools-image`;
- утилиту слоя сервис берёт из своего образа, код из папки проекта не запускает. Поэтому нужны сверка её версии с
  форматом файлов карт и новый образ после каждой правки правил слоя;
- правку карты через API проверяют те же правила из образа, что и файлы карт. Новые правила приходят только с новой
  версией образа;
- коммит в папке проекта делает человек или его агент. Сервис только пишет файлы карт: git и хуки проекта он не
  запускает, коммита из кабинета нет. Порядок для сервера решат отдельно.

Не решено (`state/service.md`): как утилита попадает в образ, как сверять её версию с форматом файлов и нужен ли в
образе git.

## Generates
- `go.mod`: `module git.stit.tech/stit-core-app/backend`, тот же путь в импортах `*.go` и `.mockery.yml`.
- README-шапка: имя `backend`, роль сервиса в stit-core-app, ссылки на strategy `../strategy/docs/projects/xpm-app/`.
- ldflags `-X main.version` / `-X main.commit` в `Dockerfile` и `Dockerfile.migrate` — как в скелете.
- лог `starting` с `component`/`version`/`commit` в `cmd/api`, `cmd/migrate` и `cmd/seed-admin` — как в скелете.
