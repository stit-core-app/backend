---
id: stack.service
kind: service
name: service
status: stable
---

# Service — идентичность сервиса

## Identity
Сервис `backend`, module path `git.stit.tech/stit-core-app/backend` — бэкенд приложения `stit-core-app`: единого
приложения для четырёх авторских методов stit, в котором первый метод — Карта процесса-опыта (КПО) — реализован в
полном объёме.

Рабочее состояние проектов и карт живёт в базе PostgreSQL: веб-кабинет показывает и правит их через HTTP API, внешние
ИИ-агенты (`Claude Code, Codex, Antigravity`) работают через тот же контракт (`openapi.json`), а в подключённый форк
стратегии заказчика сервис детерминированно пишет выгрузку в формате YAML-слоёв и пересобирает читаемый вид `map.md`.
В коде работают платформа, домены идентичности (`auth`, `user`) и домены карт КПО:
- `project` — подключённые форки стратегий в папке проектов, опись встроенных проектов и учёт папок карт;
- `xpm` — доменная модель, разбор, форматирование и применение правок `map.yaml`;
- `journal` — журнал правок `map.changes.yaml`, идемпотентность запросов, допущения агента и столкновения;
- `comment` — ветки комментариев у элементов и карты `map.comments.yaml` с удалением и возвратом;
- `finding` — находки смыслового аудита и машинной проверки утилитой слоя `map.findings.yaml` и решения по ним;
- `exchange` — сборка и создание карт, правка и разбор столкновений по API, запись файлов в форк после правки и по
  таймеру, показ разницы, перенос правок с диска в базу и перезапись файлов.

Приложение устанавливается локально на компьютер в Docker из образов в GHCR или разворачивается на VPS через хаб
`stit-core-app/infra`. Какая копия карт является главной в каждом режиме — `persistence.md` § Engine.

- `project-slug`: `app` — каталог проекта приложения в репозитории стратегии (`docs/projects/app/`).
- `service-slug`: `backend`.
- `strategy-path`: `../strategy` — соседняя рабочая копия `stit-core-app/strategy` в корне проекта.

## Versioning
Semver `vX.Y.Z`: тег кода — цельный релиз этого репозитория, теги корня, стратегии и версии обвязки шаблона
(`template/vX.Y.Z`) с ним не смешиваются. Версию и коммит зашивают ldflags `-X main.version` / `-X main.commit` в
`Dockerfile` и `Dockerfile.migrate` при запуске `make release`. `make build` собирает всё дерево без ldflags (`version`
— `dev`, `commit` — `unknown`). На старте `cmd/api`, `cmd/migrate` и `cmd/seed-admin` пишут структурный лог `starting`
с полями `component`, `version`, `commit`.

## Binaries
- `cmd/api` — единый runtime-процесс: HTTP API, дренаж outbox, подписчики NATS и фоновые задачи `timerkit`, а также
  подкоманда `/app healthcheck`.
- `cmd/migrate` — миграции китов и приложения, init-контейнер перед `api`.
- `cmd/seed-admin` — идемпотентная заводка и сброс пароля единственной учётной записи установки (в образе `backend` —
  `/seed-admin`).

`make release` собирает два образа (`linux/amd64`) в lockstep с одним тегом:
- `backend` — `/app` (`cmd/api`), `/seed-admin`, копия утилиты слоя КПО в `/opt/layer-tools`, опись встроенных
  проектов в `/opt/builtin` и каталог данных `/app-data` (`65532:65532`) на базе `gcr.io/distroless/python3-debian13:nonroot`;
- `backend-migrate` — `/app` (`cmd/migrate`) и SQL-миграции `/migrations` на базе `gcr.io/distroless/static-debian12:nonroot`.

Оба образа закреплены по `@sha256:`, работают под `UID 65532` без shell, пакетного менеджера, `git` и Chromium. Скрипт
`scripts/release.sh` отправляет образы в реестр хоста `origin` (`git.stit.tech/stit-core-app/backend{,-migrate}:vX.Y.Z`),
а для локальной установки пользователей релизные образы публикуются в GHCR (`ghcr.io/stit-core-app/backend{,-migrate}:vX.Y.Z`,
контур установки и выкатки — `stit-core-app/infra`). Печать PDF подготовки (`xpm.py prep-pdf` с Chromium) в образ
бэкенда не входит (бэклог `layer-pdf`).

Утилита слоя КПО — копия `layer-tools/` из тега `v2.7.0` шаблона стратегии `business-strategy-template` (пакеты Python
ставятся по хешам `layer-tools/requirements.lock`, байткод компилируется при сборке образа). Пакет
`internal/platform/layertool` сверяет схемы форка с отпечатками тегов `v2.0.0`–`v2.7.0` в `layer-tools/manifest.json`
и вызывает утилиту на безопасном временном снимке без симлинков: для проверки карт (`xpm.py check`), пересборки
производного `map.md` (`xpm.py build`) и чтения реестра правил (`xpm.py rules`). Код из папки подключённого проекта
сервис никогда не исполняет.

Коммит в папке стратегии делает человек или его агент: сервис читает и атомарно пишет файлы карт (`persistence.md` §
Engine), не запуская `git` и хуки проекта.

## Generates
- `go.mod`: `module git.stit.tech/stit-core-app/backend`, тот же путь в импортах `*.go` и `.mockery.yml`.
- Шапка `README.md`: роль сервиса `stit-core-app/backend`, связь со `strategy/` и хабом `stit-core-app/infra`.
- ldflags `-X main.version` / `-X main.commit` в `Dockerfile` и `Dockerfile.migrate`.
- лог `starting` с `component`/`version`/`commit` в `cmd/api`, `cmd/migrate` и `cmd/seed-admin`.
