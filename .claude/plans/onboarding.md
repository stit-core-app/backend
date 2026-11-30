---
status: in-progress
parent: —
blocked-by: —
---

# onboarding — бэкенд stit-core-app из шаблона

## Цель
Бэкенд приложения stit-core-app из шаблона `go-backend-template`: стек спроектирован, платформа развёрнута под
проект, затем — домены карт методов по артефактам strategy. Первый выпуск приложения — смотреть и править карту КПО.

## Контекст
- Карта проекта — `../CLAUDE.md`; продукт и домены — strategy, `../strategy/docs/projects/xpm-app/`.
- Стек — `docs/stack/`, 8 артефактов: платформа шаблона без изменений, `identity: own`, пользователь установки один.
- Инфраструктура — вариант А: установка на компьютере человека, вход на 127.0.0.1, кабинет, бэкенд, Postgres, NATS.
- Remote `template` — шаблон в Gitea, push в него закрыт; `origin` появится вместе с репо в Gitea.

## Не входит
- Режим `local` и утилита слоя в образе — бэклог `local-mode`, `layer-tools-image`.
- Вход только по логину и паролю без `verification` — бэклог `single-user-login`.
- Push, теги и релиз образов.

## Критерии приёмки
- [x] **AC1** — 8 артефактов `docs/stack/` stable. Проверка: `make validate-stack-docs A=--stable` → OK
  - Подтверждено: `make validate-stack-docs A=--stable` → `OK (8 file(s) checked)`
- [x] **AC2** — module path, README, CONTRIBUTING и SECURITY — проекта. Проверка: `head -1 go.mod` →
  `module git.stit.tech/stit-core-app/backend`; `make check` → `✓ check clean`
  - Подтверждено: `head -1 go.mod` → `module git.stit.tech/stit-core-app/backend`; `make check` → `✓ check clean`
- [ ] **AC3** — домены карт КПО в графе `cmd/api`. Проверка: `make check` → `✓ check clean`, модули доменов в
  `domainModules`
- [ ] **AC4** — канал обвязки без push. Проверка: `git remote get-url --push template` → `no_push`; `make doctor` →
  строка `template:`

## Шаги
### Стек и платформа
- [x] **S1** — 10 мин: планы шаблона сняты, план онбординга заведён
  - Проверка: `make plan-check` → OK · Зависит от: —
  - Сделано: `backlog.md` — пункты проекта, `handoff.md` — `_пусто_`; `make check` → `✓ check clean`. Review:
    принимает сессия корня — дифф отдан, ревью не проводилось
- [x] **S2** — 15 мин: стек спроектирован — 8 артефактов stable
  - Проверка: `make validate-stack-docs A=--stable` → OK · Закрывает: AC1 · Зависит от: S1
  - Сделано: `docs/stack/` — 8 артефактов, `identity: own`; `make validate-stack-docs A=--stable` → OK, `make check`
    → `✓ check clean`. Review: принимает сессия корня — дифф отдан, ревью не проводилось
- [x] **S3** — 20 мин: платформа развёрнута — module path, README, CONTRIBUTING, SECURITY (`/de-template`)
  - Проверка: `make check` → `✓ check clean` · Закрывает: AC2 · Зависит от: S2
  - Сделано: A.1 — module path в `go.mod`, `*.go`, `.mockery.yml`; A.2 — README, CONTRIBUTING, SECURITY проекта;
    A.3 — `.env.example` скелета: набор китов и доменов тот же; A.4 — с S1; Phase B — `Generates` всех восьми
    «как в скелете», wiring без правок; `make check` → `✓ check clean`. Review: принимает сессия корня — дифф
    отдан, ревью не проводилось
### Домены и финал
- [ ] **S4** — 1 ч 30 мин: домены карт КПО по черновику доменов strategy — карта из файлов в базе, чтение по API
  - Проверка: `make check` → `✓ check clean` · Закрывает: AC3 · Зависит от: S3, домены в strategy
- [ ] **S5** — 10 мин: домены идентичности — `own`, остаются; вход одного пользователя — бэклог `single-user-login`
  - Проверка: `make check` → `✓ check clean` · Зависит от: S4
- [ ] **S6** — 5 мин: финал — версия обвязки в `make doctor`, push в шаблон закрыт, план удалён
  - Проверка: `git remote get-url --push template` → `no_push` · Закрывает: AC4 · Зависит от: S5

## Решения
- Форк — клон ветки `main` шаблона с историей и без его тегов, как «Use this template» из README: `main` на три
  коммита документации и один `fix(release)` новее тега `template/v1.6.0`, `.template/version` — `template/v1.6.0`.
- Стек записан фоновым агентом без раундов stack-deep-dive: решения — из задания сессии корня (module path, имя
  сервиса, cookie-сессия шаблона, один пользователь) и принятого варианта А инфраструктуры; остальное — дефолты
  шаблона. Артефакты stable по заданию на `/de-template`, сверка с архитектором — на ревью диффа.
- `project-slug` — `xpm-app`: каталог проекта в strategy; переименование проекта в strategy правит
  `docs/stack/service.md` тем же шагом.

## Открытые вопросы
- [ ] **Q1** — `JWT_AUDIENCE=backend` и `HTTP_TRUST_PROXY_HOPS=1` за входом Traefik установки — значения для хаба —
  блокирует: — — к кому: владелец

## Где мы сейчас
Горизонт: 2–3 часа · масштаб: пачка до трёх шагов.
S1–S3 закрыты: стек stable, платформа под проект, гейт зелёный. Дальше — S4: домены карт КПО по черновику доменов
strategy (`/scaffold`, вариант domain; миграции и новый env — с «да»).
