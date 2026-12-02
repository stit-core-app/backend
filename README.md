<div align="center">

# backend

### Бэкенд stit-core-app — приложения для карт методов stit

Один кабинет, в котором смотрят и правят карты методов stit: Карту процесса-опыта, Карту реализации историй,
Карту гипотез и LinkedSWOT. Пилот — Карта процесса-опыта.

**Это план.** Данные карт будут жить в базе сервиса: кабинет покажет их, агент пользователя прочитает и поправит
через API, а в стратегию заказчика сервис запишет выгрузку в формате слоёв. В коде есть только платформа и вход
(`auth`, `user`).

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
[`docs/stack/`](docs/stack/README.md); откуда сюда приходят задачи и что репо отдаёт инфраструктуре —
[`docs/reference/ecosystem.md`](docs/reference/ecosystem.md).

## Что внутри

В сервисе — платформа, домены идентичности (`auth`, `user`) и домены карт КПО (`project`, `xpm`, `journal`,
`exchange`): проект подключает форк стратегии из папки проектов, карты загружаются из его файлов в базу и читаются
по API.
Писем сервис не шлёт, регистрации нет: учётную запись установки заводит `seed-admin`.

- **HTTP** — huma/v2 поверх chi, OpenAPI 3.1 (`openapi.json`), structured errors.
- **БД** — Postgres: pgx/v5 + sqlc, golang-migrate; `cmd/migrate` — init-контейнер.
- **DI** — uber/fx, один runtime-бинарь `cmd/api`: HTTP, дренаж outbox, подписчики NATS, джобы.
- **Вход** — cookie-сессия по адресу почты и паролю; учётную запись администратора заводит `cmd/seed-admin`. Решено
  выпускать команду в образе `backend`, в сборке этого нет.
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

`git.stit.tech` снаружи закрыт: строка с `insteadOf` — для тех, у кого есть к нему доступ. Без доступа подключите
зеркало `golibinfra` с GitHub — раздел «Сборка вне нашей инфраструктуры» в
[профиле stit-core](https://github.com/stit-core). Образы и e2e (`make release`, `make e2e`) без доступа не
проверены: `Dockerfile` берёт модули по SSH.

## Команды

`make help` — полный список; concise-by-default. Канонический гейт — **`make check`**.
Правила и маршруты работы в репо — [`CLAUDE.md`](CLAUDE.md), начать — `/smartdev`.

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
