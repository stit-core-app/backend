---
status: blocked
parent: —
blocked-by: ответы архитектора на блокеры state/auth.md и state/config.md и его «да» на stable (Q1)
---

# onboarding — бэкенд stit-core-app из шаблона

## Цель
Бэкенд приложения stit-core-app из шаблона `go-backend-template`: стек спроектирован, платформа развёрнута под
проект, затем — домены карт методов по артефактам strategy. Первый выпуск приложения — смотреть и править карту КПО.

## Контекст
- Карта проекта — `../CLAUDE.md`; продукт и домены — strategy, `../strategy/docs/projects/xpm-app/`.
- Стек — `docs/stack/`, 8 черновиков (`draft`): платформа шаблона без изменений, `identity: own`. Вопросы
  архитектору — `.claude/skills/stack-deep-dive/state/auth.md` и `config.md`.
- Инфраструктура — вариант А: установка на компьютере человека, вход на 127.0.0.1, кабинет, бэкенд, Postgres, NATS.
- Remote `template` — шаблон в Gitea, push в него закрыт; `origin` нет, ветка `main` следит за `template/main`:
  первая отправка — с `git push -u origin main`.

## Не входит
- Режим `local` и утилита слоя в образе — бэклог `local-mode`, `layer-tools-image`.
- Вход только по логину и паролю без `verification` — бэклог `single-user-login`.
- Push, теги и релиз образов.

## Критерии приёмки
- [ ] **AC1** — 8 артефактов `docs/stack/` stable с «да» архитектора, в `state/` нет блокеров. Проверка:
  `make validate-stack-docs A=--stable` → OK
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
- [ ] **S2** — 30 мин: архитектор отвечает на блокеры и подтверждает стек, 8 артефактов stable
  - Проверка: `make validate-stack-docs A=--stable` → OK · Закрывает: AC1 · Зависит от: S1
- [ ] **S3** — 20 мин: платформа развёрнута по stable-стеку (`/de-template`): остались A.3 и Phase B
  - Проверка: `make check` → `✓ check clean` · Закрывает: AC2 · Зависит от: S2
### Домены и финал
- [ ] **S4** — 1 ч 30 мин: домены карт КПО по черновику доменов strategy — карта из файлов в базе, чтение по API
  - Проверка: `make check` → `✓ check clean` · Закрывает: AC3 · Зависит от: S3
- [ ] **S5** — 10 мин: домены идентичности — `own`, остаются; вход одного пользователя — бэклог `single-user-login`
  - Проверка: `make check` → `✓ check clean` · Зависит от: S4
- [ ] **S6** — 5 мин: финал — версия обвязки в `make doctor`, push в шаблон закрыт, план удалён
  - Проверка: `git remote get-url --push template` → `no_push` · Закрывает: AC4 · Зависит от: S5

## Решения
- Форк — клон ветки `main` шаблона с историей и без тегов, а не тег `template/v1.6.0`, который назван в задании.
  README ведёт через «Use this template» (ветка по умолчанию), а клон тега оставил бы репо без ветки: создавать
  ветки агенту нельзя. `main` новее тега на пять коммитов (четыре `docs` и `fix(release)`), `.template/version` —
  `template/v1.6.0`. Выбор — Q3.
- Стек — черновики фонового агента без раундов stack-deep-dive. Из задания — module path, имя сервиса,
  cookie-сессия шаблона и один пользователь; из варианта А — Postgres и NATS без Redis и S3; остальное — дефолты
  шаблона, сверенные с кодом. Подтверждения архитектора нет.
- Отступление: A.1, A.2 и A.4 `/de-template` прошли до подтверждённого стека — агент сам поставил артефактам
  `stable`, статус возвращён в `draft`. A.1 и A.2 стоят на значениях из задания, A.1 — чистая замена пути модуля.
- `project-slug` — `xpm-app`: каталог проекта в strategy; переименование проекта в strategy правит
  `docs/stack/service.md` тем же шагом.

## Открытые вопросы
- [ ] **Q1** — ответы на блокеры `state/auth.md` и `state/config.md`, затем «да» на stable восьми артефактов —
  блокирует: S2 — к кому: архитектор
- [ ] **Q2** — A.3: сверить `.env.example` с `docs/stack/config.md`; агенту файлы `.env*` закрыты правилами сессии
  корня, он файл не открывал — блокирует: S3 — к кому: сессия корня
- [ ] **Q3** — оставить форк от `main` шаблона или взять ровно тег `template/v1.6.0` — блокирует: первый push —
  к кому: сессия корня

## Где мы сейчас
Горизонт: 2–3 часа · масштаб: пачка до трёх шагов.
Из `/de-template` сделаны A.1 (module path), A.2 (README, CONTRIBUTING, SECURITY) и A.4 (планы и handoff). A.3 не
делали, Phase B ждёт stable: в черновиках `Generates` — «как в скелете», код платформы — шаблонный. Следующий
шаг — S2, за ним A.3 и Phase B. Вне `APP_ENV=dev` сервис не стартует с лог-mailer домена `verification`: это
блокер в `state/auth.md`, без ответа установка у человека не поднимется.
