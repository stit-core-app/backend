---
status: blocked
parent: —
blocked-by: stable стека (Q1)
---

# onboarding — бэкенд stit-core-app из шаблона

## Цель
Бэкенд приложения stit-core-app из шаблона `go-backend-template`: стек спроектирован, платформа развёрнута под
проект, вход — только для одного пользователя, затем — домены карт методов по артефактам strategy. Первый выпуск
приложения — смотреть и править карту КПО.

## Контекст
- Карта проекта — `../CLAUDE.md`; продукт и домены — strategy, `../strategy/docs/projects/xpm-app/`.
- Стек — `docs/stack/`, 8 черновиков (`draft`): `identity: own`, платформа — как в шаблоне, с меткой входа агента
  (S8). Где решение ещё не в коде, артефакт так и пишет. Открытые вопросы и дела —
  `.claude/skills/stack-deep-dive/state/`.
- Инфраструктура — `stit-core-app/infra`: на компьютере — Traefik на 127.0.0.1, кабинет, бэкенд, Postgres и NATS.
  Сервер открывают по домену с HTTPS или без домена, через SSH.
- Форк взят с ветки `main` шаблона, коммит `be4f47b234f3c8b14182144be75448eb9fdfa95a`, с полной историей и без тегов.
  Почему — «Решения». Первый перенос обвязки — с этим коммитом в `FROM`: бэклог `template-update-base`.
- Remote `template` — шаблон в Gitea, push в него закрыт. `origin` — репо в Gitea, `github` — зеркало; ветка `main`
  следит за `origin/main`. Шаблон берётся только через `/upgrade`.

## Не входит
- Печать PDF в образе бэкенда и образы в GHCR — бэклог `layer-pdf`, `ghcr-images`.
- Команда установки, которой агент пользователя шлёт запросы, — репо `stit-core-app/infra`.
- Push, теги и релиз образов.

## Критерии приёмки
- [ ] **AC1** — 8 артефактов `docs/stack/` stable с «да» архитектора, в `state/` нет блокеров. Проверка:
  `make validate-stack-docs A=--stable` → OK;
  `grep -RlE '\*\*blocker\*\*' .claude/skills/stack-deep-dive/state/` → пусто
- [x] **AC2** — module path, README, CONTRIBUTING и SECURITY — проекта. Проверка: `head -1 go.mod` →
  `module git.stit.tech/stit-core-app/backend`; `make check` → `✓ check clean`
  - Подтверждено: `head -1 go.mod` → `module git.stit.tech/stit-core-app/backend`; `make check` → `✓ check clean`
- [x] **AC3** — домены карт КПО в графе `cmd/api`. Проверка: `make check` → `✓ check clean`, модули доменов в
  `domainModules`
  - Подтверждено: `domainModules` в `cmd/api/main.go` — `project`, `xpm`, `journal` и `exchange` рядом с `user` и
    `auth`; `make check` → `✓ check clean`; `make e2e` → 17 passed: `test_connect_load_read_maps` подключает
    учебный форк, грузит и читает его карту через стек
- [ ] **AC4** — канал обвязки без push. Проверка: `git remote get-url --push template` → `no_push`; `make doctor` →
  строка `template:`
- [ ] **AC5** — A.3 и Phase B `/de-template` сделаны по stable-стеку. Проверка: в `.env.example` есть каждая строка
  Required env из `docs/stack/config.md`; граф `cmd/api` сходится с `Generates` артефактов; `make check` →
  `✓ check clean` (boot-тест берёт окружение из `.env.example`)
- [x] **AC6** — регистрация закрыта, домена `verification` в сервисе нет, вне `APP_ENV=dev` сервис стартует без
  почтового сервера. Проверка: тест — `POST /api/auth/register` не заводит учётную запись; в `openapi.json` нет
  операций `verification`; `/security-review` — находки исправлены или отклонены с причиной; `make check` →
  `✓ check clean`
  - Подтверждено: `TestBoot_NoRegistration` — 404, `users` пуста; операций `verification` в `openapi.json` нет;
    `TestBoot_OutsideDev` → PASS; `/security-review` S1–S5 — high 0, medium 0, low 2, исправлены (`b6454d5`,
    `14e8096`); `make check` → `✓ check clean`
- [x] **AC7** — правки агента отличаются от правок человека по метке входа. Проверка: тест — у запроса через вход
  агента метка есть, через вход человека её нет; `/security-review` — находки исправлены или отклонены с причиной;
  `make check` → `✓ check clean`
  - Подтверждено: `TestSessions` → PASS — запись аудита правки под сессией агента несёт `metadata.agent`, под сессией
    человека той же учётной записи — нет, claim `agent` несут access-токены входа агента и его обновлений;
    `/security-review` S8 — high 0, medium 0, low 1 (L1 — выкатка, закрыт блоком INFRA-HANDOFF); `make check` →
    `✓ check clean`

## Шаги
### Стек и платформа
- [x] **S1** — 10 мин: планы шаблона сняты, план онбординга заведён
  - Проверка: `make plan-check` → OK · Зависит от: —
  - Сделано: `backlog.md` — пункты проекта, `handoff.md` — `_пусто_`; `make check` → `✓ check clean`. Review:
    независимое ревью форка — переделывать не нужно; ошибки документов исправлены, остальное — шаги и бэклог
- [ ] **S2** — 30 мин: архитектор подтверждает стек, 8 артефактов stable; проверки AC5 — на дереве после этого
  - Проверка: `make validate-stack-docs A=--stable` → OK · Закрывает: AC1, AC5 · Зависит от: S1, S3
- [x] **S3** — 20 мин: платформа развёрнута по стеку с «да» (`/de-template`): A.3 и Phase B
  - Проверка: `make check` → `✓ check clean` · Закрывает: AC2 · Зависит от: S1
  - Сделано: A.3 — `.env.example` по `config.md`: `JWT_AUDIENCE=backend` среди обязательных, решённые значения
    установки, `seed-admin`, установка — `stit-core-app/infra`; seed INFRA-HANDOFF — в `handoff.md`. Phase B — граф
    `cmd/api`, `cmd/migrate`, ldflags и лог `starting` сходятся с `Generates` шести артефактов («как в скелете»),
    правок кода нет. `make check` → `✓ check clean`. Review: принимает оркестратор — дифф отдан, ревью не проводилось
### Вход
- [x] **S7** — регистрация закрыта, `verification` снят: учётную запись заводит только `seed-admin`
  - Ведёт план `close-registration`, сроки — в нём; дифф — ещё через `/security-review`. Шаг стоит до S4: иначе
    домены карт появятся в сервисе, где зарегистрироваться может кто угодно. Что учесть — «Решения».
  - Проверка: проверки AC6 и `make check` → `✓ check clean` · Закрывает: AC6 · Зависит от: S3
  - Сделано: план `close-registration` закрыт — регистрации, `verification` и его таблиц нет, учётная запись одна,
    её блокировку и пароль возвращает `seed-admin`; коммиты от `87a917f` до `bb2d023`. `make check` →
    `✓ check clean`, `make e2e` → 16 passed. Review: отдельный агент, `/security-review` S1–S5 — high 0, medium 0,
    low 2, исправлены
- [x] **S8** — метка входа агента: по ней правки агента отличаются от правок человека
  - Ведёт план `mark-agent-login`, сроки — в нём; дифф — ещё через `/security-review`. Меняются
    `internal/platform/identity` и `internal/platform/authgate`. Метка нужна до API правок карт: правки агента без
    неё не отличить. S4 от шага не зависит: он только читает карты.
  - Проверка: проверки AC7 и `make check` → `✓ check clean` · Закрывает: AC7 · Зависит от: S7
  - Сделано: план `mark-agent-login` закрыт — вход с `agent: true` ставит метку сессии (`agent_sessions`), claim
    `agent` несут access-токены входа и обновлений, `identity.Identity.Agent` видят домены, запись аудита под сессией
    агента несёт `metadata.agent`; документы и INFRA-HANDOFF — по коду; коммиты от `8f0dbf6`. Проверки AC7:
    `TestSessions` → PASS, `/security-review` S8 → high 0, medium 0, low 1, `make check` → `✓ check clean`,
    `make e2e` → 16 passed. Review: отдельный агент, `/security-review` S8 — high 0, medium 0, low 1 (L1 — выкатка,
    закрыт блоком INFRA-HANDOFF)
### Домены и финал
- [x] **S4** — домены карт КПО по черновику доменов — карта из файлов в базе, чтение по API
  - План `kpo-maps-read` закрыт, история — `git log`.
  - Проверка: `make check` → `✓ check clean` · Закрывает: AC3 · Зависит от: S3, S7
  - Сделано: план `kpo-maps-read` — домены `project`, `xpm`, `journal` и `exchange`, миграции `0010`–`0013`: проект
    подключает форк из папки проектов, «сборка» грузит карты в базу после проверки утилитой слоя, карты проекта и
    карта целиком — по API; документы стека и INFRA-HANDOFF — по коду; коммиты от `a176b05`. `make check` →
    `✓ check clean`, `make e2e` → 17 passed. Review: отдельный агент, код и безопасность — high 0, medium 1,
    low 9; medium и low 2–9 исправлены, карта отказа загрузки в ответе — бэклог `load-refused-map`
- [x] **S5** — 10 мин: домены идентичности — `own`: `auth` и `user` остаются доменами проекта, `verification` снят в S7
  - Проверка: `make check` → `✓ check clean` · Зависит от: S4
  - Сделано: `identity: own` в `docs/stack/auth.md`, `auth` и `user` — в `domainModules`, prune не нужен, правок кода
    нет; `make check` → `✓ check clean`
- [ ] **S6** — 5 мин: финал — версия обвязки в `make doctor`, push в шаблон закрыт, план удалён
  - Проверка: `git remote get-url --push template` → `no_push` · Закрывает: AC4 · Зависит от: S5, S8

## Решения
- База форка — `be4f47b` на `main`, а не тег `template/v1.6.0`: `main` новее тега на пять коммитов (четыре `docs` и
  `fix(release)`). Код сервиса они не меняют, но приносят общий `/plan` и заголовок INFRA-HANDOFF, которого ждёт хаб.
  `.template/version` — `template/v1.6.0`. История полная, поэтому `make template-update` без `FROM` взял бы базой
  этот тег и снова принёс бы правки, которые в форке уже есть.
- A.1, A.2 и A.4 `/de-template` сделаны до подтверждения стека — это отступление от порядка. A.1 — чистая замена пути
  модуля, A.2 — тексты README, CONTRIBUTING и SECURITY, A.4 — планы и handoff. Стек остаётся `draft`.
- S3 и S7 идут до S2: владелец дал «да» на стек и велел оставить статусы артефактов `draft`, `stable` — его отдельное
  слово. Гейт `/de-template` ждёт `stable`, поэтому A.3 и Phase B идут по черновику с этим «да» — отступление от скилла.
  AC5 требует `stable`-стек: его закрывает S2, проверки AC5 повторяются на его дереве.
- Стек — дефолты шаблона, сверенные с кодом, и решения: вход, cookie, данные, состав образа, срок журнала аудита,
  хранение событий outbox. Раундов stack-deep-dive не было, подтверждения архитектора нет.
- S7, что учесть:
  - регистрация — операция `registerUser` в `internal/domain/user/delivery/http/handler.go`, публичные операции
    перечислены в `cmd/api/api_test.go` (`publicOperations`). Комментарий над `userErrors` в `handler.go` ссылается на
    раздел SECURITY.md «Принятые компромиссы» и «требование продукта», раздел называется «Известные ограничения» —
    исправить вместе с операцией;
  - тесты и харнес заводят пользователей регистрацией (`cmd/api/identity_test.go`, `test/conftest.py`) — им нужен
    другой способ; `test/e2e/test_event_flow.py` проверяет подтверждение адреса;
  - `verification` стоит в `cmd/api/main.go`, `cmd/api/http.go`, `cmd/migrate/sources/sources.go`, `.mockery.yml`,
    `sqlc.yaml` и `scripts/tools/mutants.txt`. Его таблицы удаляет новая миграция с эффектом (`persistence.md`);
  - `.template/identity` называет путь домена: без каталога падает `TestIdentityPaths`, эту строку форк убирает сам;
  - проза шаблона называет то, что уйдёт, и при `identity: own` `TestProseReferencesExist` её отвергнет. Это
    `/api/auth/register` (`.claude/skills/plan/references/plan-template.md`, `docs/reference/architecture.md`) и файлы
    `verification` с тестом `TestContracts` (`.claude/skills/scaffold/references/event.md`). Прозу шаблона и гейт
    правят только с «да», лучше — сначала в шаблоне;
  - `PASSWORD_RESET_MAIL_PAUSE` и стрим `verification` уходят из env — INFRA-HANDOFF для `stit-core-app/infra`;
  - права домена карт проверяет его `policy.go`, одного входа мало;
  - вопросы без блокера в `state/auth.md`: роль `client` и `seed-admin` с другим адресом.
- `project-slug` — `xpm-app`: каталог проекта в strategy; переименование проекта в strategy правит
  `docs/stack/service.md` тем же шагом.

## Открытые вопросы
- [ ] **Q1** — «да» на stable восьми артефактов — блокирует: S2 — к кому: архитектор

## Где мы сейчас
Горизонт: 2–3 часа · масштаб: пачка до трёх шагов.
`/de-template` пройден целиком: S3 закрыл A.3 и Phase B по стеку с «да», AC2 подтверждён, seed INFRA-HANDOFF — в
`handoff.md`. Стек — `draft`: S2, AC1 и AC5 ждут слова `stable`. S7 и S8 закрыты: регистрации и `verification` нет,
учётная запись одна; правки агента отличаются по метке входа; ревью безопасности обоих шагов пройдено, проверки AC7
прошли — в «Сделано» S8. S4 и S5 закрыты: карты КПО из файлов форка — в базе, чтение — по API, AC3 подтверждён,
ревью диффа пройдено; домены идентичности остаются. Следующий — S6 после S2: стек ждёт слова `stable`.
