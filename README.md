<div align="center">

# go-backend-template

### Go HTTP-бэкенд со стандартами из коробки

Шаблон Go-бэкенда экосистемы stit: huma/v2 + chi + pgx/v5 + sqlc + uber/fx,
поверх китов [`golibinfra`](https://github.com/stit-core/golibinfra). Структурные логи,
тесты и релиз встроены: вы пишете домены, а не обвязку.

[![License](https://img.shields.io/badge/license-Apache--2.0-2563eb)](LICENSE)
[![Часть stit](https://img.shields.io/badge/stit-открытые_шаблоны-6366f1)](https://github.com/stit-core)
[![Go](https://img.shields.io/badge/Go-00ADD8)](#что-внутри)
[![API](https://img.shields.io/badge/API-huma%2Fv2_%2B_OpenAPI_3.1-0ea5e9)](#что-внутри)
[![DB](https://img.shields.io/badge/DB-pgx_%2B_sqlc-22c55e)](#что-внутри)
[![Logging](https://img.shields.io/badge/logging-structured_slog-8b5cf6)](#что-внутри)

</div>

> Разработка идёт в приватном Gitea (`git.stit.tech/stit-core/go-backend-template`), публичное зеркало — [github.com/stit-core/go-backend-template](https://github.com/stit-core/go-backend-template). Как с ним работать вне инфраструктуры stit — в [профиле stit-core](https://github.com/stit-core).

---

## Место в экосистеме

```
business-strategy-template (<org>/strategy)   ← проектирование: сервисы и их домены
        │  scaffold доменов в Go по stable-артефактам
        ▼
go-backend-template (<org>/backend)  ← вы здесь   ──► stit-core/golibinfra
        │  make release → образы в registry
        ▼
project-infra-template-compose (<org>/infra)   ← хаб: программы сквозных задач, выкатка (make bump)
```

Репо проекта лежат папками в его корне `~/git/<org>/`, и вся работа ведётся из корня —
[устройство корня](https://github.com/stit-core/project-infra-template-compose/blob/main/docs/reference/project-root.md).

Образы уходят в container registry Gitea (`git.stit.tech`): путь `<host>/<org>/<репо>` выводится из
`git remote get-url origin`, в коде не зашит. Конфиг и секреты — обычные env, их задаёт
`<org>/infra`. Как сюда приходят агенты и что репо отдаёт и берёт —
[`docs/reference/ecosystem.md`](docs/reference/ecosystem.md).

## Как начать

В Gitea помечен `template: true`. Путь от форка к своему проекту ведёт `/init-service` — планом с
этапами: проектирование стека (`docs/stack/`; домены — в соседнем strategy-репо, без него — по
описанию) → `/de-template` (module path, README, платформа) → свои домены → домены идентичности
(`auth`, `user`, `verification`: остаются, если учётные записи живут в сервисе, иначе их удаляет prune)
→ проект, который ничего не помнит про шаблон.

```bash
# 1. Use this template → <org>/<service>, склонировать; remote шаблона — без его тегов (теги обвязки
#    template/* приносит make template-update), push в него закрыт: иначе случайный push проекта уйдёт
#    в шаблон, а через его зеркало — на GitHub:
git remote add --no-tags template git@git.stit.tech:stit-core/go-backend-template.git
git remote set-url --push template no_push
# 2. (один раз на машину) доступ к приватным модулям той же Gitea (хост — тот же, что в module path):
git config --global url.git@git.stit.tech:.insteadOf https://git.stit.tech/
# 3. pinned dev-tools, git-хуки и зелёный gate (make setup выводит хост из go.mod и предупреждает,
#    если insteadOf не настроен):
make setup && make check
# 4. онбординг:
claude                 # → /init-service
```

Не правьте фундамент руками до этого: docs первичны, код разворачивается по ним.

## Что внутри

- **HTTP** — huma/v2 поверх chi, OpenAPI 3.1, structured errors.
- **БД** — pgx/v5 + sqlc (typed queries), golang-migrate.
- **DI** — uber/fx. Один runtime-бинарь `cmd/api` (HTTP + outbox-drain + NATS-subs
  + jobs); `cmd/migrate` — отдельный образ, init-контейнер.
- **Платформа** — [`golibinfra`](https://github.com/stit-core/golibinfra): HTTP и контракт
  ошибок, Postgres и миграции, структурные логи, JWT и сессии, outbox и NATS JetStream, аудит,
  brute-force, метрики и трейсы (OTLP), health-пробы, jobs, часы.
- **DDD** — артефакты доменов в соседнем strategy-репо; маппинг в Go —
  [`docs/reference/domain-mapping.md`](docs/reference/domain-mapping.md).
- **Тесты** — unit (`-race`), integration (testcontainers), fuzz, mockery v3, e2e (pytest).
- **Гейт** — `make check` (его же гоняет pre-push хук), состав — [`CLAUDE.md`](CLAUDE.md) § Команды.

## Команды

`make help` — полный список; concise-by-default. Канонический гейт — **`make check`**.
Полный гайд агента — [`CLAUDE.md`](CLAUDE.md); точка входа в сессию — `/smartdev`.

```bash
make check        # гейт перед push (состав — CLAUDE.md § Команды)
make gen          # регенерация sqlc, mockery и openapi.json
make e2e          # поднять docker-стек → pytest → снести
make release VERSION=vX.Y.Z   # api + migrate образы в registry (skill /release)
```

## Документация

Карта — [`docs/README.md`](docs/README.md):
- Онбординг форка — `/init-service`; контрибьютору —
  [`contributing.md`](docs/contributing.md).
- Reference — [architecture](docs/reference/architecture.md) ·
  [release](docs/reference/release.md) · [ecosystem](docs/reference/ecosystem.md).
- Design SoT — домены в соседнем strategy-репо · [`docs/stack/`](docs/stack/README.md).

## E2E

Типизированный pytest-харнес `test/` поверх docker-compose стека
(postgres/nats/migrate/api и зависимости китов графа — `scripts/tools/kits.sh`). Нужен Docker;
`./.env.local` (`E2E_ADMIN_*`, шаблон — `.env.local.example`) опционален — без него креды
seed-admin по умолчанию. Детали — `test/README.md`.

```bash
make e2e          # весь набор
make e2e-smoke    # только -m smoke (шаг make release)
```

## Release

Зона репо: **код → образ в registry, STOP.** Выкатка — `make bump` в `<org>/infra`. Одна
команда `make release VERSION=vX.Y.Z` (skill `/release`). Полностью —
[`docs/reference/release.md`](docs/reference/release.md).

## Часть экосистемы stit

Это один из открытых шаблонов stit (Apache-2.0) — фундамент «-1 уровня»,
берите бесплатно и владейте. Карта всех шаблонов и точка входа —
**[витрина stit](https://github.com/stit-core)**. Нужна
команда, стандарт или поддержка — **[пишите в Telegram @gommgo](https://t.me/gommgo)**.

## Лицензия

**Apache-2.0** — см. [`LICENSE`](LICENSE).
