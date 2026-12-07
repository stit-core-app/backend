# Экосистема — роль сервиса и контракт с хабом

Краткая выжимка для этого репозитория: место в корне проекта, соседи, как сюда приходят ИИ-агенты,
что сервис отдаёт в хаб и что читает у соседей. Полный канон карты и операционного флоу —
`docs/reference/ecosystem.md` хаба `<org>/infra` (форк `project-infra-template-compose`, соседняя
рабочая копия `../infra`), устройство корня проекта —
[project-root.md](https://github.com/stit-core/project-infra-template-compose/blob/main/docs/reference/project-root.md).

## Роль

`go-backend-template` форкается в `<org>/backend` (дополнительный Go-сервис организации —
`<org>/<имя>`): HTTP API с контрактом `openapi.json`, дренаж outbox, подписчики NATS JetStream и
фоновые задачи `timerkit` в одном бинаре `cmd/api`; миграции БД — в отдельном init-образе
`cmd/migrate`. Зона ответственности репозитория — код, тесты и выпуск образов в реестр; выкатка на
серверы выполняется только через хаб `<org>/infra`. Имя репозитория задаёт путь образа и имя сервиса
в хабе.

```text
<org>/strategy ──домены (design-time источник истины, только чтение)──► <org>/backend (этот репо) ◄── golibinfra
                                                                               │ make release (/release)
                                                                               ▼
                                                         реестр Gitea: <host>/<org>/<репо>{,-migrate}:vX.Y.Z
                                                                               │ make bump SVC=<репо> TAG=vX.Y.Z
                                                                               ▼
                                                         <org>/infra — рантайм проекта (Compose на VPS) и хаб
```

## Соседи в корне проекта

Шаблоны `stit-core/*` форкаются в репозитории организации `<org>/*`. Проект живёт в единой папке
`~/git/<org>/` из шаблона корня `harness-template`: в корне лежат карта `CLAUDE.md` (`AGENTS.md`) и
общая обвязка сессии (`.claude/` и `.agents/`), а форки организации клонируются внутрь вложенными
папками репо (`../<name>`).

| Шаблон → форк | Роль |
|---|---|
| `harness-template` → `<org>/harness` | корень проекта: карта `CLAUDE.md` (`AGENTS.md`), общие запреты сессии и скиллы корня |
| `business-strategy-template` → `<org>/strategy` | design-time источник истины: бизнес, продукты, облик, макеты, FSD-карта, сервисы и их домены, ИТ-периметр |
| `project-infra-template-compose` → `<org>/infra` | рантайм проекта (Docker Compose на VPS) и **хаб**: сквозные программы, выкатка через хаб (`make bump`) и приёмка |
| `go-backend-template` → `<org>/backend` | этот репозиторий — Go-сервис (API, события, фоновые задачи и миграции); сервис `backend` из коробки в стеке хаба |
| `spa-frontend-template` → `<org>/frontend` | React SPA (кабинет за логином на `app.${DOMAIN}`, `/api/*` на тот же бэкенд — один origin) |
| `seo-frontend-template` → `<org>/site` | Astro SEO-сайт (индексируемый контент на `${DOMAIN}`) |
| `telegram-bot-template` → `<org>/<bot>` | Telegram-бот (Python, `aiogram` + `aiogram-dialog`) |
| `mobile-template` → `<org>/mobile` | KMP-приложение Android и iOS; выпуск — в магазины приложений |

Библиотеки подключаются зависимостью и не форкаются: `golibinfra` — Go-киты этого сервиса,
`pylibinfra` — Python-киты бота. Эталонное живое приложение четырёх методов развивается в
организации `stit-core-app` (`harness`, `strategy`, `frontend`, `backend`, `infra`).

## Как сюда приходят агенты

- **Из корня проекта** — основной маршрут. Продукт до кода продумывается в `<org>/strategy`
  (материалы заказчика → продукт и параллельно набросок дизайн-системы → интерфейс / слой страницы →
  макет → FSD-карта → домены, сервисы, ИТ-периметр; осознанный пропуск фиксируется долгом). Работу
  ведёт сессия корня `~/git/<org>/` (`Claude Code, Codex, Antigravity`) — сама или фоновым агентом во
  вложенной папке этого репо. Сквозная задача ведётся программой в `.claude/plans/` хаба: её фаза
  приходит сюда и исполняется планом здесь (`/plan`, `parent: infra:<slug>`) строго обвязкой этого
  репо (`CLAUDE.md` / `AGENTS.md`, правила `.claude/rules/` и `.agents/rules/`, скиллы и гейт
  `make check`). Обратно в хаб уходят образы в реестре (`/release`), блок `INFRA HANDOFF` и дифф на
  ревью (след фиксируется строкой `Review:` по `CLAUDE.md` § Готово).
- **Прямая сессия внутри папки репо** — штатный режим для локальных задач сервиса с той же
  обвязкой; изменения инфра-поверхности (таблица rule `infra-impact`) передаются хабу блоком
  `/infra-handoff`.

Во всех режимах действуют общие принципы **инженерной дотошности и гигиены**: глубокое продумывание
архитектуры и гонок до правки кода, проверка живого рантайма и граничных режимов вместо догадок,
сверка контрактов сквозь все слои до первопричины, удаление старого кода и хвостов конфигов тем же
коммитом, запрет ручных хотфиксов по SSH мимо Git, явный `mem_limit` у контейнеров в Compose хаба (на
VPS со сжатым разделом `zram` `zstd`), контроль чистоты логов без тихих `WARN`/`ERROR` и уборка
временных артефактов.

## Что репо отдаёт

- **Образы** `<host>/<org>/<репо>:vX.Y.Z` (`cmd/api`) и `<host>/<org>/<репо>-migrate:vX.Y.Z`
  (`cmd/migrate` + SQL) единым lockstep-тегом — `make release` (скилл `/release`, детали —
  [release.md](release.md)). Путь выводится из `git remote get-url origin` в реестр Gitea
  (`REGISTRY_HOST`, по умолчанию `git.stit.tech`).
- **Контракт API `openapi.json`** на теге релиза — потребители (`<org>/frontend`, `<org>/mobile`)
  обновляют у себя снимок спеки с соседней рабочей копии `../backend` на теге релиза; изменения API
  передаются в блоке `INFRA HANDOFF` с адресатом «потребители API» (`WHO`), а ломающие изменения
  согласуются с фазами клиентов до выкатки бэкенда.
- **Блок `=== INFRA HANDOFF · <org>/<svc> vX.Y.Z ===`**: `<РЕПО>_TAG` с путём образов + содержимое
  накопителя `.claude/plans/handoff.md` (`make release`).
- **Остановка после `/release`.** Выкатка через хаб — `make bump SVC=<репо> TAG=vX.Y.Z` в
  `<org>/infra` (обновляет `<РЕПО>_TAG` в `.env` на VPS, запускает `<репо>-migrate`, пересоздаёт
  сервис и ждёт `healthy`, при сбое откатывает тег; проверка — `make ps` и чистота логов сервиса).
  Откат релиза с миграцией приложения — через `migrate down` образом откатываемого релиза перед
  `make bump` ([release.md § Откат](release.md#откат)). Команды `make bump`, `make ship` и `ssh` из
  этого репо не выполняются.

## Что репо берёт

- **Домены — из `../strategy`** (design-time источник истины, только на чтение):
  `docs/projects/<slug>/services/<svc>/domains/<ctx>/`, общие value-объекты — `services/_shared/`,
  границы сервиса — паспорт сервиса `services/<svc>/README.md`. Поля `project-slug`, `service-slug`
  и `strategy-path` заданы в паспорте `docs/stack/service.md` § Identity; по ним `/scaffold`
  разворачивает код ([domain-mapping.md](domain-mapping.md)). Проектируются домены в стратегии
  (`/domain-deep-dive`).
- **Киты — `golibinfra`** (версия в `go.mod`, перечень китов — README `golibinfra` § Киты). Общие
  примитивы живут в `golibinfra`, а не локально (`architecture.md` § Граница с golibinfra); подъём
  версии — по аннотациям тегов через `/upgrade`.
- **Обвязка — из шаблона `go-backend-template`**: пути `.template/paths` (`CLAUDE.md`, `AGENTS.md`,
  обновляемые правила и скиллы `.claude/` и `.agents/`, скрипты, `Makefile`, `Dockerfile*`,
  `.golangci.yml`, `internal/archtest`, справочники шаблона); точечные правки кода форка вне этих
  путей переносятся по запросу через `PATHS=` из разделов `Безопасность` и `Платформа` аннотации
  тега. Версия хранится в `.template/version`, канал обновлений — `remote template` с закрытым push
  (`no_push`), проверка новых тегов — `make doctor`, перенос — `make template-update` (`/upgrade`).
- **Конфигурация и секреты — из окружения контейнера.** На сервере их задаёт `<org>/infra` через
  `.env` на VPS и интерполяцию в `compose/*.yml`. Схема переменных сервиса фиксируется в
  `docs/stack/config.md` и `.env.example`; реальные секреты в репозиторий не попадают.
