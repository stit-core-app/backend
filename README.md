<div align="center">

# stit-core-app / backend

### Go-бэкенд единого приложения для четырёх авторских методов stit

Проекты и карты Карты процесса-опыта в PostgreSQL, детерминированный обмен с YAML-слоями `strategy/` и единый REST API для веб-кабинета и ИИ-агентов.

[![License](https://img.shields.io/badge/license-Apache--2.0-2563eb)](LICENSE)
[![Standard](https://img.shields.io/badge/stit--core-go--backend--template-6366f1)](https://github.com/stit-core/go-backend-template)

</div>

---

[stit-core-app](https://github.com/stit-core-app) — единое stateless-приложение для четырёх авторских методов stit:
Карты процесса-опыта и Карты реализации историй (методы Андрея Шапиро), Карты гипотез и LinkedSWOT (методы
Александра Бындю). Этот репозиторий — его бэкенд на Go с базой PostgreSQL 17 и шиной NATS JetStream. Первый метод —
**Карта процесса-опыта** — реализован и работает в полном объёме; домены остальных методов подключаются рядом поверх
общего контекста проектов, правок, комментариев и находок.

Design-time источник истины — файлы подключённого форка стратегии в Git (`strategy/`): бэкенд загружает карты с
проверкой утилитой слоя, хранит рабочее состояние и журнал в базе, а после правок детерминированно пишет выгрузку
обратно в YAML-слои форка и пересобирает `map.md` без расхода токенов. Внешние ИИ-агенты (`Claude Code, Codex, Antigravity`)
работают через тот же открытый REST API ([`openapi.json`](openapi.json), OpenAPI 3.1), что и веб-кабинет.

## Что умеет бэкенд

- **Вход и сессии агента.** Одна учётная запись на установку без саморегистрации и почтового сервера (заводится через
  `cmd/seed-admin`); cookie-сессии (`HttpOnly`, `SameSite=Strict`, `Secure`) с проверкой `Origin`, ротацией refresh,
  антибрутфорсом и явной меткой сессии агента (`agent: true`) в токене и журнале аудита.
- **Проекты и встроенные примеры.** Подключение форков стратегий со сверкой версий и отпечатков схем слоя
  (`v2.0.0`–`v2.7.0`), описание проекта, сводка карт и архив. В образ встроены два проекта (`builtin/`): «stit-core»
  с картой по умолчанию «Как работать со stit-core» и учебный проект «Сеть клиник» с картой «Визит к врачу».
- **Карты и детерминированная правка.** Сборка карт из файлов стратегии, создание новой карты, чтение перечня, полной
  карты и дерева файлов; атомарные правки узлов, полей, линий (включая подписи веток таблиц решений), перенос и отмена
  своей правки с идемпотентностью по ключу запроса и проверкой итога утилитой слоя КПО.
- **Допущения агента и столкновения.** Правки из сессии агента ложатся допущениями (человек подтверждает, отклоняет или
  отменяет свой ответ), а правки со старой ревизии по занятым элементам фиксируются столкновением без затирания данных.
- **Обмен с файлами `strategy/`.** Атомарная запись файлов слоя карты, журнала правок, комментариев, находок и
  производного читаемого вида сразу после коммита правки и фоновым догоном. При правке файлов на диске
  мимо приложения сервис считает разницу и переносит её в базу либо перезаписывает файлы только после подтверждения;
  `git` и хуки проектов бэкенд не запускает.
- **Комментарии и находки.** Ветки комментариев у элементов и карты целиком (ответы, статус «решён», удаление и
  возврат) и единый список находок смыслового аудита и машинной проверки слоя с решениями человека.

## Установка всего приложения

Бэкенд работает в стеке вместе с веб-кабинетом, PostgreSQL 17, NATS JetStream и входным прокси Traefik. Весь стек
поднимается локально в Docker одной командой из готовых публичных образов в GHCR (а также выкатывается на VPS через
хаб) по инструкции в репозитории [stit-core-app/infra](https://github.com/stit-core-app/infra).

## Локальная разработка и гейты

Требуются Go (версия в [`go.mod`](go.mod)), Docker и `python3`:

```bash
make setup          # подключить git-хуки и поставить закреплённые dev-инструменты
make check          # полный гейт перед коммитом и push (100% покрытие internal/ и pkg/)
make e2e            # поднять Docker-стек, прогнать pytest e2e-набор и убрать стенд
```

Локальный запуск процесса отдельно: `make local-deps-up` поднимает PostgreSQL и NATS в Docker и печатает переменные
окружения (образец — [`.env.example`](.env.example)), миграции накатывает `make migrate-up`, сервис запускает
`go run ./cmd/api`, остановка зависимостей — `make local-deps-down`.

**Сборка вне инфраструктуры stit (с GitHub):**

Платформа опирается на библиотеку китов [golibinfra](https://github.com/stit-core/golibinfra) по пути
`git.stit.tech/stit-core/golibinfra`. С доступом к `git.stit.tech` настройте SSH-подмену один раз на машину:
`git config --global url.git@git.stit.tech:.insteadOf https://git.stit.tech/`. Вне контура `git.stit.tech` переключите
модуль на публичное зеркало GitHub актуального тега из `go.mod`:

```bash
go mod edit -replace git.stit.tech/stit-core/golibinfra=github.com/stit-core/golibinfra@v1.9.1
go mod tidy
```

*(Сборка релизных Docker-образов в [`Dockerfile`](Dockerfile) и [`Dockerfile.migrate`](Dockerfile.migrate) загружает
приватный модуль по SSH через `--ssh default`.)*

| Команда | Назначение |
|---|---|
| `make check` | канонический гейт (`fmt-check` + `vet` + `lint` + `migrations-check` + `test-int` + `build` + `gen-check` + `cover-check`) |
| `make test` · `make test-int` | быстрые юнит-тесты (`-race`) без Docker · совмещённый прогон с `testcontainers` |
| `make gen` · `make gen-check` | регенерация `sqlc`, моков `mockery` и контракта `openapi.json` · проверка отсутствия дрейфа |
| `make fmt` · `make lint` | форматирование `gofumpt -extra` + порядок тегов `tagalign` · статический анализ `golangci-lint` |
| `make mutate` | мутационный прогон по `scripts/tools/mutants.txt` (`A=--anchors`, `A=--build`, `A=--strict`) |
| `make e2e` · `make e2e-smoke` | полный e2e-харнес `test/` (`ruff`, `mypy`, Docker-стек и `pytest`) · смоук-набор `-m smoke` |
| `make validate-stack-docs` · `make plan-check` | проверка паспортов стека `docs/stack/` и планов `.claude/plans/` |
| `make template-update` | перенос обновлений обвязки из `go-backend-template` (скилл `/upgrade`) |
| `make release VERSION=vX.Y.Z` | выпуск lockstep-образов `backend` и `backend-migrate` и печать блока `INFRA HANDOFF` (`/release`) |

## Архитектура, гигиена и документация

Стек: Go 1.26, `huma/v2` поверх `chi`, `pgx/v5` + `sqlc` + `golang-migrate`, единый процесс `cmd/api` на `uber/fx` и
китах `golibinfra` (`httpkit`, `pgkit`, `logkit`, `telemetry`, `authnkit`, `bruteforcekit`, `auditkit`, `outboxkit`,
`natskit`, `timerkit`, `healthkit`, `clockkit`), изолированные бизнес-домены `internal/domain/` (`auth`, `user`,
`project`, `xpm`, `journal`, `comment`, `finding`, `exchange`), платформенная обёртка утилиты слоя
`internal/platform/layertool`, копия утилиты `layer-tools/` и опись встроенных проектов `builtin/`.

- **Верификация живого рантайма и сквозных контрактов.** Домены строятся по артефактам проектирования из соседней
  рабочей копии `../strategy/docs/projects/app/`; границы слоёв, таблицы ошибок RFC 9457, вызовы `policy` и живые
  ссылки в документации проверяет `internal/archtest`, 100% покрытие `internal/` и `pkg/` подтверждается на реальных
  контейнерах `testcontainers`, силу тестов держит мутационный раннер `make mutate`, а контракт образов и HTTP —
  e2e-харнес `test/`.
- **Чистая архитектура и ресурсная дисциплина.** Базовые образы (`distroless/python3-debian13:nonroot` для `backend` с
  `cmd/api`, `cmd/seed-admin`, `/opt/layer-tools`, `/opt/builtin` и `distroless/static-debian12:nonroot` для
  `backend-migrate`, оба под `UID 65532`) закреплены по `@sha256:`. В Compose хаба `stit-core-app/infra` контейнерам
  заданы явные лимиты памяти `mem_limit` (стандарт VPS — `zram` `zstd`), ручные хотфиксы мимо Git запрещены, а логи
  проверяются на отсутствие тихих `WARN` и `ERROR`.

| Документ | О чём |
|---|---|
| [`CLAUDE.md`](CLAUDE.md) / [`AGENTS.md`](AGENTS.md) | операционное ядро и роутер для ИИ-агентов (`Claude Code, Codex, Antigravity`), старт — `/smartdev` |
| [`docs/README.md`](docs/README.md) | полная карта документации репозитория |
| [`docs/stack/service.md`](docs/stack/service.md) · [`docs/stack/README.md`](docs/stack/README.md) | паспорт сервиса `stit-core-app/backend` и 8 платформенных артефактов стека |
| [`docs/reference/architecture.md`](docs/reference/architecture.md) | слои домена, порты и адаптеры, `fx`, контракт ошибок API и outbox |
| [`docs/reference/ecosystem.md`](docs/reference/ecosystem.md) | место сервиса в корне проекта, связь со `strategy/` и хабом `infra/` |
| [`docs/reference/release.md`](docs/reference/release.md) | выпуск lockstep-образов, `INFRA HANDOFF` и порядок отката |
| [`layer-tools/README.md`](layer-tools/README.md) · [`builtin/README.md`](builtin/README.md) | обновление копии утилиты слоя КПО и устройство встроенных проектов |
| [`test/README.md`](test/README.md) | типизированный pytest e2e-харнес и Docker-стек |
| [`docs/contributing.md`](docs/contributing.md) · [`CONTRIBUTING.md`](CONTRIBUTING.md) · [`SECURITY.md`](SECURITY.md) | обвязка `.claude/` и `.agents/`, правила вклада и модель безопасности |

## Репозитории `stit-core-app`

| Репозиторий | Назначение |
|---|---|
| [harness](https://github.com/stit-core-app/harness) | корень проекта: единая карта `CLAUDE.md` / `AGENTS.md` и корневые скиллы |
| [strategy](https://github.com/stit-core-app/strategy) | проектирование: продукт, КРИ, экраны, тексты, дизайн-система, макет, FSD-карта, домены |
| [frontend](https://github.com/stit-core-app/frontend) | веб-кабинет приложения: общая оболочка, проекты и интерактивный холст карты |
| **backend** | бэкенд (Go + PostgreSQL): проекты и карты, детерминированный обмен со `strategy/`, REST API (этот репозиторий) |
| [infra](https://github.com/stit-core-app/infra) | локальная установка в Docker из образов в GHCR и выкатка через хаб на VPS |

Основа репозитория — шаблон [`go-backend-template`](https://github.com/stit-core/go-backend-template) и библиотека
китов [`golibinfra`](https://github.com/stit-core/golibinfra) стандарта [`stit-core`](https://github.com/stit-core).
Карта процесса-опыта — метод Андрея Шапиро ([ashapiro.ru/xpm](https://ashapiro.ru/xpm)); `stit-core-app` — независимая
реализация авторских методов без копирования товарных знаков, текстов и логотипов авторов.

## Лицензия

**Apache-2.0** — см. [`LICENSE`](LICENSE).
