---
status: blocked
parent: —
blocked-by: «да» на миграцию, которая удаляет таблицы verification (Q1), и на прозу шаблона (Q2)
---

# close-registration — регистрация закрыта, verification снят

## Цель
Учётную запись в бэкенде stit-core-app заводит только `seed-admin`: публичной регистрации нет, домена `verification`
(подтверждение адреса и сброс пароля по почте) в сервисе нет, вне `APP_ENV=dev` сервис стартует без почтового
сервера. Это шаг S7 плана `onboarding`: он идёт до доменов карт, иначе карты появятся в сервисе, где
зарегистрироваться может кто угодно.

## Контекст
- Решение продукта — `docs/stack/auth.md`, таблица в начале: учётная запись одна, её заводит первый `make up`
  установки через `seed-admin`, почтовый сервер не нужен. Стек — `draft` с «да» на направление.
- Регистрация — операция `registerUser` (`internal/domain/user/delivery/http/handler.go`) и `user.Usecase.Register`: он
  публикует `user.events.registered.v2`, единственный подписчик которого — `verification`. Публичные операции —
  `publicOperations` в `cmd/api/api_test.go`. Комментарий над `userErrors` в `handler.go` ссылается на раздел
  SECURITY.md «Принятые компромиссы», а раздел называется «Известные ограничения».
- `verification` стоит в `cmd/api/main.go` (`domainModules`), `cmd/api/http.go` (`registerHTTP`),
  `cmd/migrate/sources/sources.go` (outbox `outbox_verification`), `.mockery.yml`, `sqlc.yaml`,
  `scripts/tools/mutants.txt`; в env — `PASSWORD_RESET_MAIL_PAUSE` и стрим `verification` в `NATS_JS_STREAM_NAMES`; в
  прозе форка — `SECURITY.md`, `test/README.md`; в стеке — `auth.md`, `config.md`, `messaging.md`, `persistence.md`,
  `runtime.md`. Операции домена: `confirmEmail`, `requestPasswordReset`, `confirmPasswordReset`.
- Таблицы `verification` — `password_resets` и `email_verifications`: создаёт `migrations/0001_users.up.sql`, меняют
  0003, 0004, 0006 и 0007. Ключ `user_id` → `users(id) ON DELETE CASCADE`, на них никто не ссылается. Таблица
  `outbox_verification` — кита: её создаёт источник outboxkit `TableMigrations` со своей таблицей версий.
- Данных в таблицах нет: вне `APP_ENV=dev` сервис не стартует с dev-заглушкой писем, регистрации на установке не было.
  Миграции установка могла накатить — тогда таблицы есть, но пустые. В dev-базах и тестах — только тестовые строки.
- Тесты и харнес заводят пользователей регистрацией: `cmd/api/identity_test.go` (`sessionAPI.register`, шаги
  boot-теста), `test/conftest.py`, `test/scenarios/`; `test/e2e/test_event_flow.py` проверяет поток
  `user.events.registered.v2` → `verification`. Другие пути есть: `internal/testkit/pgseed` (`InsertUser`), профиль
  `seed-admin` стенда e2e (`test/stack/compose.yml`).
- `.template/identity` называет пути `verification`; без каталога падает `TestIdentityPaths`. Шапка файла велит
  проекту со своей идентичностью, который убрал путь, править его строку.
- Проза шаблона называет то, что уйдёт, а при `identity: own` `TestProseReferencesExist` сверяет её с репо и
  `openapi.json`: `/api/auth/register` (`.claude/skills/plan/references/plan-template.md`,
  `docs/reference/architecture.md`), каталог `internal/domain/verification/delivery/nats/`, его `contract_test.go` и
  тест `TestContracts` (`.claude/skills/scaffold/references/event.md`). Исключения гейта — `proseAllowlist` в
  `internal/archtest/harness_test.go`, файле шаблона.
- Правила: `migrations/` и правка гейта — «Сначала спросить» `CLAUDE.md`; миграция, удаляющая таблицы, и правка
  прозы или гейта шаблона — с отдельным «да» (Q1, Q2). Коммит шага — на зелёном `make check`, push — пачкой с «да».

## Не входит
- Роль `client` и колонка `users.email_verified` остаются: снять их — отдельные миграции с проверкой ролей.
- Забытый пароль возвращает повторный `seed-admin` с тем же адресом: задаёт новый пароль и закрывает сессии.
  Отдельной операции нет.
- `seed-admin` в образе `backend` — бэклог `seed-admin-image`; метка входа агента — S8 плана `onboarding`.
- Правка шаблона `go-backend-template` — отдельная задача в его репо (вариант Q2).

## Критерии приёмки
- [ ] **AC1** — регистрации нет: `POST /api/auth/register` не заводит учётную запись. Проверка: boot-тест `cmd/api` —
  ответ 404, пользователей в базе не прибавилось; `registerUser` нет в `openapi.json` и в `publicOperations`
- [ ] **AC2** — домена `verification` в сервисе нет. Проверка: `git ls-files internal/domain/verification` → пусто; в
  `openapi.json` нет `confirmEmail`, `requestPasswordReset`, `confirmPasswordReset`; в `.env.example`
  `NATS_JS_STREAM_NAMES=user` и нет `PASSWORD_RESET_MAIL_PAUSE`
- [ ] **AC3** — вне `APP_ENV=dev` сервис стартует без почтового сервера. Проверка: boot-тест с `APP_ENV=prod` и env
  установки (`JWT_AUDIENCE`, `COOKIE_SECURE=true`, ключ не из примеров) → `/ready` 200
- [ ] **AC4** — таблиц `password_resets` и `email_verifications` нет в схеме, `down` их возвращает. Проверка: лесенка
  `cmd/migrate/migrate_test.go` → PASS; после `make migrate-up` таблиц нет
- [ ] **AC5** — тесты и харнес заводят пользователей без регистрации. Проверка: `make check` → `✓ check clean`;
  `make e2e` → PASS
- [ ] **AC6** — дифф прошёл `/security-review`: находки исправлены или отклонены с причиной. Проверка: строка `Review:`
  в коммитах шагов S2–S4
- [ ] **AC7** — инфра знает, что меняется. Проверка: в `.claude/plans/handoff.md` блоки — env (стрим `verification`,
  `PASSWORD_RESET_MAIL_PAUSE`) и миграция с эффектом; `make plan-check` → OK

## Шаги
### Тесты без регистрации
- [ ] **S1** — 1 ч: тесты и харнес заводят пользователей без регистрации — Go-тесты через `pgseed.InsertUser`,
  харнес e2e — через профиль `seed-admin` стенда или вставкой в базу; способ для роли `client` выбирает шаг
  - Проверка: `make check` → `✓ check clean`; `make e2e` → PASS · Закрывает: AC5 · Зависит от: Q1, Q2 (код плана — после
    обоих ответов)
### Снять verification и регистрацию
- [ ] **S2** — 1 ч 30 мин: `verification` снят — код, граф, маршруты, источник outbox, env, `.mockery.yml`,
  `sqlc.yaml`, мутанты (`make mutate A=--anchors` → OK), строки `.template/identity`, `SECURITY.md`,
  `test/README.md`, артефакты стека и проза по ответу на Q2; e2e потока `user.events.registered.v2` → `verification`
  снят. INFRA-HANDOFF env
  - Проверка: `make check` → `✓ check clean`; `make gen-check` → без дрейфа · Закрывает: AC2, AC3, AC7 · Зависит от:
    S1, Q2
- [ ] **S3** — 45 мин: новая миграция удаляет `password_resets` и `email_verifications` со строкой `-- infra-handoff:`,
  `down` возвращает их в форме после 0007. INFRA-HANDOFF миграции
  - Проверка: `make migrate-up` и `make migrate-down` → применяется и откатывается; `make check` → `✓ check clean` ·
    Закрывает: AC4, AC7 · Зависит от: S2, Q1
- [ ] **S4** — 1 ч: регистрации нет — `registerUser`, `user.Usecase.Register`, событие `user.events.registered.v2` и
  их тесты сняты; `publicOperations`, комментарий над `userErrors`, `SECURITY.md`, `auth.md` и `messaging.md` — по
  коду
  - Проверка: boot-тест — `POST /api/auth/register` → 404; `make check` → `✓ check clean` · Закрывает: AC1 · Зависит
    от: S2, Q2
- [ ] **S5** — 1–2 ч: `seed-admin` отказывает, если есть учётная запись с другим адресом (по ответу на Q3)
  - Проверка: `make test PKG=./internal/domain/user/...` → PASS; `make check` → `✓ check clean` · Зависит от: S4, Q3
### Ревью
- [ ] **S6** — 45 мин: `/security-review` диффа S2–S5, находки исправлены или отклонены с причиной
  - Проверка: `make check` → `✓ check clean`; `make e2e` → PASS · Закрывает: AC6 · Зависит от: S3, S4

## Решения
- Сначала снимается `verification`, потом регистрация: `verification` — подписчик `user.events.registered.v2`, и его
  контракт-тест публикует событие настоящим `user.Usecase.Register`. В обратном порядке гейт красный между шагами.
- Регистрация снимается целиком, без заглушки с отказом: публичная операция без дела — лишняя поверхность для
  `/security-review`, а `POST /api/auth/register` получает 404 роутера.
- Сроки — с гейтом; всего около 5–6 ч. По Q2-A к ним добавляется задача шаблона (около 3 ч) и перенос обвязки (около
  45 мин).

## Открытые вопросы
- [ ] **Q1** — миграция, которая удаляет таблицы `verification` — блокирует: S1–S4 — к кому: владелец
  - Удаляет `password_resets` и `email_verifications` с их индексами. Данных нет (см. «Контекст»), на таблицы никто не
    ссылается. Обратима по схеме: `down` пересоздаёт их пустыми; данные — одноразовые ссылки со сроком, их не
    возвращаем. Миграция с эффектом: строка `-- infra-handoff:` и блок — перед выкаткой проверить на установке, что
    таблицы пусты; migrate идёт init-контейнером перед `api`, порядок выкатки обычный.
  - **A (рекомендую)** — новая миграция удаляет две таблицы приложения, `outbox_verification` остаётся пустой таблицей
    кита. Схема совпадает с кодом, лесенка up/down её держит. 45 мин.
  - **B** — то же и ещё `outbox_verification` с таблицей версий её источника. Следов домена в базе нет, но миграция
    приложения удаляет таблицы, которые создал кит, — чужая зона. +30 мин.
  - **C** — таблицы не трогать: снять только код. Риска и «да» на удаление нет, но в схеме мёртвые таблицы, а `0001`
    создаёт их в каждой новой установке. 0 мин.
  - Не рекомендую: переписать `0001` и `0003`–`0007` — установка могла их накатить, а правило запрещает править
    накатившуюся миграцию.
- [ ] **Q2** — проза шаблона и `TestProseReferencesExist` — блокирует: S1, S2, S4 — к кому: владелец
  - Мёртвыми станут `/api/auth/register` в `plan-template.md` и `architecture.md`, каталог, `contract_test.go` и
    `TestContracts` в `event.md`. Строки `.template/identity` форк правит сам по шапке файла.
  - **A** — сначала шаблон: гейт `go-backend-template` понимает свою идентичность без `verification` — решение во
    frontmatter `auth.md`, пути домена списком в `.template/`, проза о них сверяется самопроверкой шаблона, как у
    `identity: external`; шаг prune в `init-service`; примеры в прозе — на `/api/auth/login`. Затем тег шаблона и
    `/upgrade` форка (бэклог `template-update-base`). Около 3 ч в шаблоне и 45 мин перенос, S2 и S4 ждут тега. Плюсы:
    гейт проверяет всё, форк не расходится с шаблоном, следующий проект без почты не упрётся. Минусы: дольше всего,
    нужны «да» на правку гейта шаблона, его выпуск и push, первый перенос обвязки.
  - **B** — только форк: поправить три файла прозы шаблона. 20 мин. Плюсы: быстро, гейт не ослаблен. Минусы: файлы
    шаблона расходятся с ним — конфликт при каждом `make template-update`, ловушка в шаблоне остаётся.
  - **C (рекомендую)** — B сейчас и задача A в шаблоне отдельно: перенос обвязки после её тега берёт версию шаблона,
    конфликт — один раз. 20 мин сейчас. Плюсы: S7 и домены карт не ждут шаблон, расхождение временное. Минусы: тот же
    текст правится дважды.
  - Не рекомендую: строки в `proseAllowlist` — ослабление гейта в файле шаблона, проза остаётся мёртвой. 10 мин.
- [ ] **Q3** — `seed-admin` с другим адресом заводит вторую запись с полными правами, а прежняя продолжает входить —
  блокирует: S5 — к кому: владелец. Рекомендация — отказывать, если запись с другим адресом уже есть: учётная запись
  одна. Без шага S5 — оставить и описать в `SECURITY.md`

## Handoff
- `stit-core-app/infra`: из env уходят стрим `verification` (`NATS_JS_STREAM_NAMES=user`) и
  `PASSWORD_RESET_MAIL_PAUSE` — блок в S2; миграция удаляет две таблицы — блок в S3, перед выкаткой проверить, что они
  пусты.

## Где мы сейчас
Горизонт: 2–3 часа · масштаб: пачка до трёх шагов.
План составлен, код не начат: ждёт «да» на Q1 и Q2. Рекомендации — Q1-A и Q2-C. После ответов — S1, S2 и S3 одной
пачкой, около 3 ч 15 мин с гейтами.
