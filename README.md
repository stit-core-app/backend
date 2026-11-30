<div align="center">

# backend

### Бэкенд stit-core-app — приложения для карт методов stit

Один кабинет, в котором смотрят и правят карты методов stit: Карту процесса-опыта, Карту реализации историй,
Карту гипотез и LinkedSWOT. Пилот — Карта процесса-опыта. Данные карт живут в базе сервиса: кабинет показывает
их, агент читает и правит через API, а в стратегию заказчика сервис пишет выгрузку в формате слоёв.

</div>

---

## Место в проекте

```
stit-core-app/strategy   ← проектирование: продукт, экраны, домены, сервисы
        │  домены в Go по stable-артефактам
        ▼
stit-core-app/backend    ← вы здесь        ──► stit-core/golibinfra
        │  make release → образы
        ▼
stit-core-app/infra      ← установка и выкатка
```

Репо проекта лежат папками в его корне, и работа ведётся оттуда: карта проекта — `../CLAUDE.md`, продукт и
домены — `../strategy/docs/projects/xpm-app/`. Платформа сервиса — артефакты стека
[`docs/stack/`](docs/stack/README.md); как сюда приходят агенты и что репо отдаёт хабу —
[`docs/reference/ecosystem.md`](docs/reference/ecosystem.md).

## Что внутри

В сервисе — платформа и домены идентичности (`auth`, `user`, `verification`); домены карт проектируются в
strategy.

- **HTTP** — huma/v2 поверх chi, OpenAPI 3.1 (`openapi.json`), structured errors.
- **БД** — Postgres: pgx/v5 + sqlc, golang-migrate; `cmd/migrate` — init-контейнер.
- **DI** — uber/fx, один runtime-бинарь `cmd/api`: HTTP, дренаж outbox, подписчики NATS, джобы.
- **Вход** — cookie-сессия по адресу и паролю; учётную запись администратора заводит `cmd/seed-admin`.
- **Платформа** — [`golibinfra`](https://github.com/stit-core/golibinfra): HTTP и контракт ошибок, Postgres и
  миграции, структурные логи, сессии, outbox и NATS JetStream, аудит, защита от перебора, health-пробы, джобы.
- **Тесты** — unit (`-race`), integration (testcontainers), fuzz, mockery v3, e2e (pytest).
- **Гейт** — `make check` (его же гоняет pre-push хук), состав — [`CLAUDE.md`](CLAUDE.md) § Команды.

## Начать

```bash
git config --global url.git@git.stit.tech:.insteadOf https://git.stit.tech/   # приватные модули, раз на машину
make setup && make check     # dev-tools, git-хуки и зелёный гейт
claude                       # → /smartdev
```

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
- Reference — [architecture](docs/reference/architecture.md) ·
  [release](docs/reference/release.md) · [ecosystem](docs/reference/ecosystem.md).
- Платформа — [`docs/stack/`](docs/stack/README.md); домены — соседний strategy-репо.
- Вклад — [`CONTRIBUTING.md`](CONTRIBUTING.md), безопасность — [`SECURITY.md`](SECURITY.md).

## E2E

Типизированный pytest-харнес `test/` поверх docker-compose стека (postgres/nats/migrate/api и зависимости китов
графа — `scripts/tools/kits.sh`). Нужен Docker; `./.env.local` (`E2E_ADMIN_*`, образец — `.env.local.example`)
опционален — без него креды seed-admin по умолчанию. Детали — `test/README.md`.

## Release

Зона репо: **код → образ в registry, STOP.** Выкатка — в `stit-core-app/infra`. Одна команда
`make release VERSION=vX.Y.Z` (skill `/release`). Полностью — [`docs/reference/release.md`](docs/reference/release.md).

## Лицензия

**Apache-2.0** — см. [`LICENSE`](LICENSE).
