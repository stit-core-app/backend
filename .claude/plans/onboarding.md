---
status: blocked
parent: —
blocked-by: ответ архитектора на блокер state/service.md и его «да» на стек (Q1)
---

# onboarding — бэкенд stit-core-app из шаблона

## Цель
Бэкенд приложения stit-core-app из шаблона `go-backend-template`: стек спроектирован, платформа развёрнута под
проект, вход — только для одного пользователя, затем — домены карт методов по артефактам strategy. Первый выпуск
приложения — смотреть и править карту КПО.

## Контекст
- Карта проекта — `../CLAUDE.md`; продукт и домены — strategy, `../strategy/docs/projects/xpm-app/`.
- Стек — `docs/stack/`, 8 черновиков (`draft`): `identity: own`, платформа — как в шаблоне, метку входа агента добавит
  S8. Где решение ещё не в коде, артефакт так и пишет. Открытые вопросы и дела —
  `.claude/skills/stack-deep-dive/state/`.
- Инфраструктура — `stit-core-app/infra`: на компьютере — Traefik на 127.0.0.1, кабинет, бэкенд, Postgres и NATS.
  Сервер открывают по домену с HTTPS или без домена, через SSH.
- Форк взят с ветки `main` шаблона, коммит `be4f47b234f3c8b14182144be75448eb9fdfa95a`, с полной историей и без тегов.
  Почему — «Решения». Первый перенос обвязки — с этим коммитом в `FROM`: бэклог `template-update-base`.
- Remote `template` — шаблон в Gitea, push в него закрыт. `origin` нет, ветка `main` следит за `template/main`.
  Поэтому `git pull` до первой отправки запрещён: он вольёт шаблон мимо `/upgrade`. Первая отправка — когда заведён
  `origin`, командой `git push -u origin main`: с ней `main` следит за `origin/main`. Шаблон берётся только через
  `/upgrade`.

## Не входит
- Состав образа бэкенда (утилиты слоя, печать PDF, `seed-admin`) и образы в GHCR — бэклог `layer-tools-image`,
  `seed-admin-image`, `ghcr-images`.
- Команда установки, которой агент пользователя шлёт запросы, — репо `stit-core-app/infra`.
- Push, теги и релиз образов.

## Критерии приёмки
- [ ] **AC1** — 8 артефактов `docs/stack/` stable с «да» архитектора, в `state/` нет блокеров. Проверка:
  `make validate-stack-docs A=--stable` → OK;
  `grep -RlE '\*\*blocker\*\*' .claude/skills/stack-deep-dive/state/` → пусто
- [ ] **AC2** — module path, README, CONTRIBUTING и SECURITY — проекта. Проверка: `head -1 go.mod` →
  `module git.stit.tech/stit-core-app/backend`; `make check` → `✓ check clean`
- [ ] **AC3** — домены карт КПО в графе `cmd/api`. Проверка: `make check` → `✓ check clean`, модули доменов в
  `domainModules`
- [ ] **AC4** — канал обвязки без push. Проверка: `git remote get-url --push template` → `no_push`; `make doctor` →
  строка `template:`
- [ ] **AC5** — A.3 и Phase B `/de-template` сделаны по stable-стеку. Проверка: в `.env.example` есть каждая строка
  Required env из `docs/stack/config.md`; граф `cmd/api` сходится с `Generates` артефактов; `make check` →
  `✓ check clean` (boot-тест берёт окружение из `.env.example`)
- [ ] **AC6** — регистрация закрыта, домена `verification` в сервисе нет, вне `APP_ENV=dev` сервис стартует без
  почтового сервера. Проверка: тест — `POST /api/auth/register` не заводит учётную запись; в `openapi.json` нет
  операций `verification`; `/security-review` — находки исправлены или отклонены с причиной; `make check` →
  `✓ check clean`
- [ ] **AC7** — правки агента отличаются от правок человека по метке входа. Проверка: тест — у запроса через вход
  агента метка есть, через вход человека её нет; `/security-review` — находки исправлены или отклонены с причиной;
  `make check` → `✓ check clean`

## Шаги
### Стек и платформа
- [x] **S1** — 10 мин: планы шаблона сняты, план онбординга заведён
  - Проверка: `make plan-check` → OK · Зависит от: —
  - Сделано: `backlog.md` — пункты проекта, `handoff.md` — `_пусто_`; `make check` → `✓ check clean`. Review:
    независимое ревью форка — переделывать не нужно; ошибки документов исправлены, остальное — шаги и бэклог
- [ ] **S2** — 30 мин: архитектор отвечает на блокер и подтверждает стек, 8 артефактов stable
  - Проверка: `make validate-stack-docs A=--stable` → OK · Закрывает: AC1 · Зависит от: S1
- [ ] **S3** — 20 мин: платформа развёрнута по stable-стеку (`/de-template`): остались A.3 и Phase B
  - Проверка: `make check` → `✓ check clean` · Закрывает: AC2, AC5 · Зависит от: S2
### Вход
- [ ] **S7** — регистрация закрыта, `verification` снят: учётную запись заводит только `seed-admin`
  - Ведёт отдельный план (`/plan`), он и назовёт срок; дифф — ещё через `/security-review`. Шаг стоит до S4: иначе
    домены карт появятся в сервисе, где зарегистрироваться может кто угодно. Что учесть — «Решения».
  - Проверка: проверки AC6 и `make check` → `✓ check clean` · Закрывает: AC6 · Зависит от: S3
- [ ] **S8** — метка входа агента: по ней правки агента отличаются от правок человека
  - Ведёт отдельный план (`/plan`), он и назовёт срок; дифф — ещё через `/security-review`. Меняются
    `internal/platform/identity` и `internal/platform/authgate`. Метка нужна до API правок карт: правки агента без
    неё не отличить. S4 от шага не зависит: он только читает карты. Что учесть — «Решения».
  - Проверка: проверки AC7 и `make check` → `✓ check clean` · Закрывает: AC7 · Зависит от: S7
### Домены и финал
- [ ] **S4** — 1 ч 30 мин: домены карт КПО по черновику доменов strategy — карта из файлов в базе, чтение по API
  - Проверка: `make check` → `✓ check clean` · Закрывает: AC3 · Зависит от: S3, S7
- [ ] **S5** — 10 мин: домены идентичности — `own`: `auth` и `user` остаются доменами проекта, `verification` снят в S7
  - Проверка: `make check` → `✓ check clean` · Зависит от: S4
- [ ] **S6** — 5 мин: финал — версия обвязки в `make doctor`, push в шаблон закрыт, план удалён
  - Проверка: `git remote get-url --push template` → `no_push` · Закрывает: AC4 · Зависит от: S5, S8

## Решения
- База форка — `be4f47b` на `main`, а не тег `template/v1.6.0`: `main` новее тега на пять коммитов (четыре `docs` и
  `fix(release)`). Код сервиса они не меняют, но приносят общий `/plan` и заголовок INFRA-HANDOFF, которого ждёт хаб.
  `.template/version` — `template/v1.6.0`. История полная, поэтому `make template-update` без `FROM` взял бы базой
  этот тег и снова принёс бы правки, которые в форке уже есть.
- A.1, A.2 и A.4 `/de-template` сделаны до подтверждения стека — это отступление от порядка. A.1 — чистая замена пути
  модуля, A.2 — тексты README, CONTRIBUTING и SECURITY, A.4 — планы и handoff. Стек остаётся `draft`.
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
- S8, что учесть:
  - в коде метки нет: в `identity.Identity` только `UserID` и `Role`, их заполняет
    `internal/platform/authgate/jwt.go`;
  - как устроена метка и как вход агента её получает, решает план шага;
  - если агент войдёт как человек, метки не будет — назвать это в `SECURITY.md` вместе с кодом метки;
  - `internal/platform/authgate/` — в «Сначала спросить» `CLAUDE.md`.
- `project-slug` — `xpm-app`: каталог проекта в strategy; переименование проекта в strategy правит
  `docs/stack/service.md` тем же шагом.

## Открытые вопросы
- [ ] **Q1** — ответ на блокер `state/service.md` (кто делает коммит в папке проекта), затем «да» на stable восьми
  артефактов — блокирует: S2 — к кому: архитектор

## Где мы сейчас
Горизонт: 2–3 часа · масштаб: пачка до трёх шагов.
Из `/de-template` сделаны A.1 (module path), A.2 (README, CONTRIBUTING, SECURITY) и A.4 (планы и handoff). После
независимого ревью исправлены документы стека, README, CONTRIBUTING и SECURITY. В `state/` один блокер — кто делает
коммит в папке проекта. A.3 и Phase B ждут «да» на стек, AC2 отмечает S3 — после `make check` на его дереве. Следующий
шаг — S2, за ним S3 и S7. Вне `APP_ENV=dev` сервис не стартует с dev-заглушкой писем домена `verification`, поэтому до
S7 установка у человека не поднимется.
