---
status: in-progress
parent: —
blocked-by: —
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
- [x] **AC1** — регистрации нет: `POST /api/auth/register` не заводит учётную запись. Проверка: boot-тест `cmd/api` —
  ответ 404, пользователей в базе не прибавилось; `registerUser` нет в `openapi.json` и в `publicOperations`
  - Подтверждено: `TestBoot_NoRegistration` — 404, в `users` пусто; `registerUser` и `/api/auth/register` в
    `openapi.json` — 0 строк; `publicOperations` — `loginUser`, `logoutUser`, `refreshToken`
- [x] **AC2** — домена `verification` в сервисе нет. Проверка: `git ls-files internal/domain/verification` → пусто; в
  `openapi.json` нет `confirmEmail`, `requestPasswordReset`, `confirmPasswordReset`; в `.env.example`
  `NATS_JS_STREAM_NAMES=user` и нет `PASSWORD_RESET_MAIL_PAUSE`
  - Подтверждено: `git ls-files internal/domain/verification` → пусто; три операции в `openapi.json` — 0 строк; в
    `.env.example` — `NATS_JS_STREAM_NAMES=user`, `PASSWORD_RESET_MAIL_PAUSE` — 0 строк
- [x] **AC3** — вне `APP_ENV=dev` сервис стартует без почтового сервера. Проверка: boot-тест с `APP_ENV=prod` и env
  установки (`JWT_AUDIENCE`, `COOKIE_SECURE=true`, ключ не из примеров) → `/ready` 200
  - Подтверждено: `TestBoot_OutsideDev` → PASS в `make check`
- [x] **AC4** — таблиц `password_resets` и `email_verifications` нет в схеме, `down` их возвращает. Проверка: лесенка
  `cmd/migrate/migrate_test.go` → PASS; после `make migrate-up` таблиц нет
  - Подтверждено: `TestMigrations_Ladder` и `TestMigrations_NoMailLinkTables` (все миграции на чистой базе — таблиц
    нет) → PASS в `make check`
- [x] **AC5** — тесты и харнес заводят пользователей без регистрации. Проверка: `make check` → `✓ check clean`;
  `make e2e` → PASS
  - Подтверждено: `make check` → `✓ check clean`; `make e2e` → 16 passed (26,6 с)
- [x] **AC6** — дифф прошёл `/security-review`: находки исправлены или отклонены с причиной. Проверка: итог ревью —
  строка `Review:` в коммитах исправлений
  - Подтверждено: `/security-review` S1–S5 отдельным агентом — high 0, medium 0, low 2; Н2 — `b6454d5`, Н1 —
    `14e8096`, рекомендации — `55c5b8b`, итог — в их строках `Review:`
- [x] **AC7** — инфра знает, что меняется. Проверка: в `.claude/plans/handoff.md` блоки — env (стрим `verification`,
  `PASSWORD_RESET_MAIL_PAUSE`) и миграция с эффектом; `make plan-check` → OK
  - Подтверждено: в `handoff.md` — блоки env (S2), миграции (S3) и API (S4); `make plan-check` → OK

## Шаги
### Тесты без регистрации
- [x] **S1** — 1 ч: тесты и харнес заводят пользователей без регистрации — строкой в базе, мимо API
  - Проверка: `make check` → `✓ check clean`; харнес — `ruff check`, прогон `make e2e` — в S6 · Зависит от: —
  - Сделано: boot-тесты `cmd/api` заводят учётные записи `seedUser` — строкой в `users` с хэшем хэшера кита;
    харнес — `Pg.insert_user` с копией хэша admin стека, тип пользователя теста — `SeededUser`. Регистрацию зовут
    только её тесты и поток `TestIdentity` с письмами — их снимают S2 и S4. `make check` → `✓ check clean`;
    `ruff check` харнеса — без новых находок. `make e2e` не запускался: venv харнеса нет, а его установка качает
    пакеты — прогон в S6, AC5 ждёт его. Review: принимает оркестратор — дифф отдан, ревью не проводилось
### Снять verification и регистрацию
- [x] **S2** — 1 ч 30 мин: `verification` снят — код, граф, маршруты, источник outbox, env, `.mockery.yml`,
  `sqlc.yaml`, мутанты (`make mutate A=--anchors` → OK), строки `.template/identity`, `SECURITY.md`,
  `test/README.md`, артефакты стека и проза по ответу на Q2; e2e потока `user.events.registered.v2` → `verification`
  снят. INFRA-HANDOFF env
  - Проверка: `make check` → `✓ check clean`; `make gen-check` → без дрейфа · Закрывает: AC2, AC3, AC7 · Зависит от:
    S1
  - Сделано: домена `verification` нет — граф `cmd/api`, маршруты, источник outbox `cmd/migrate`, генерация, мутанты
    (`make mutate A=--anchors` → OK); у `user` снят `MarkEmailVerified` без потребителя; `PASSWORD_RESET_MAIL_PAUSE`
    снята с проверкой и тестом. `TestIdentity` и e2e проверяют поток `user.events.updated` → outbox → JetStream,
    `TestBoot_OutsideDev` — старт с `APP_ENV=prod`. Стрим — `NATS_JS_STREAM_NAMES=user`, INFRA-HANDOFF env — в
    `handoff.md`. Проза шаблона — четыре файла по решению, glob'ы `delivery/nats` — из `paths:` двух правил; возврат —
    `rules-nats-paths`, шаблон — `template-own-identity-prune` в бэклоге. `make check` → `✓ check clean`.
    Review: принимает оркестратор — дифф отдан, ревью не проводилось
- [x] **S3** — 45 мин: новая миграция удаляет `password_resets` и `email_verifications` со строкой `-- infra-handoff:`,
  `down` возвращает их в форме после 0007. INFRA-HANDOFF миграции
  - Проверка: лесенка `TestMigrations_Ladder` и `TestMigrations_NoMailLinkTables` → PASS; `make check` →
    `✓ check clean` · Закрывает: AC4, AC7 · Зависит от: S2
  - Сделано: `0008_drop_verification_tables` — `DROP` двух таблиц со строкой `-- infra-handoff:`, `down` пересоздаёт их
    пустыми с индексами 0001, 0003, 0004, 0006 и 0007; `TestMigrations_NoMailLinkTables` — таблиц после миграций нет.
    INFRA-HANDOFF миграции — в `handoff.md`, `persistence.md` — по коду. `make check` → `✓ check clean`.
    Review: принимает оркестратор — дифф отдан, ревью не проводилось
- [x] **S4** — 1 ч: регистрации нет — `registerUser`, `user.Usecase.Register`, событие `user.events.registered.v2` и
  их тесты сняты; `publicOperations`, комментарий над `userErrors`, `SECURITY.md`, `auth.md` и `messaging.md` — по
  коду
  - Проверка: boot-тест — `POST /api/auth/register` → 404; `make check` → `✓ check clean` · Закрывает: AC1 · Зависит
    от: S2
  - Сделано: сняты операция `registerUser`, `user.Usecase.Register`, `RegisterInput` и событие
    `user.events.registered.v2` с тестами, моками и мутантами; сбой аудита проверяет `TestDelete_AuditNotWritten`,
    `make mutate` по мутантам `user` и `authlimit` → выживших нет. `TestBoot_NoRegistration` — 404 и пустая `users`;
    публичные — вход, выход и refresh; комментарий над `userErrors` без раздела SECURITY.md. Харнес — без
    `register`, негатив e2e — 404. `SECURITY.md`, `auth.md`, `messaging.md`, README и `test/README.md` — по коду.
    INFRA-HANDOFF API — в `handoff.md`. `make check` → `✓ check clean`. Review: принимает оркестратор — дифф
    отдан, ревью не проводилось
- [x] **S5** — 1–2 ч: `seed-admin` отказывает, если есть учётная запись с другим адресом, и подсказывает, как
  сменить пароль
  - Проверка: `make test PKG=./internal/domain/user/...` → PASS; `make check` → `✓ check clean` · Зависит от: S4
  - Сделано: `EnsureAdmin` заводит учётную запись, только если других нет (`ErrAnotherAccount`), под блокировкой
    заведения `LockAccountCreation`; `seed-admin` на отказ подсказывает, что новый пароль задаёт запуск с адресом
    учётной записи. Тесты — `TestEnsureAdmin_Rejected`, `TestLockAccountCreation`, `TestRun_RefusesAnotherAccount`;
    мутанты `user-01`…`user-07` и `SD1`…`SD8` убиты. `auth.md` и `.env.example` — по коду, INFRA-HANDOFF
    `seed-admin` — в `handoff.md`. `make check` → `✓ check clean`. Review: принимает оркестратор — дифф отдан,
    ревью не проводилось
### Ревью
- [x] **S6** — 45 мин: `/security-review` диффа S2–S5, находки исправлены или отклонены с причиной
  - Проверка: `make check` → `✓ check clean`; `make e2e` → PASS · Закрывает: AC5, AC6 · Зависит от: S3, S4
  - Сделано: ревью отдельного агента — high 0, medium 0, low 2. Н2 — `seed-admin` снимает блокировку учётной
    записи, тест двух запусков разом (`b6454d5`); Н1 — пароль admin стека не печатается (`14e8096`); рекомендации —
    ограничение антибрутфорса в `SECURITY.md` и RISK миграции 0008 (`55c5b8b`). `make check` → `✓ check clean`;
    `make e2e` → 16 passed

## Решения
- Сначала снимается `verification`, потом регистрация: `verification` — подписчик `user.events.registered.v2`, и его
  контракт-тест публикует событие настоящим `user.Usecase.Register`. В обратном порядке гейт красный между шагами.
- Регистрация снимается целиком, без заглушки с отказом: публичная операция без дела — лишняя поверхность для
  `/security-review`, а `POST /api/auth/register` получает 404 роутера.
- Миграция — новая, удаляет `password_resets` и `email_verifications` со строкой `-- infra-handoff:`; пустая таблица
  кита `outbox_verification` остаётся. Это слово владельца на миграцию с удалением.
- Проза шаблона правится в форке: `/api/auth/register` в `plan-template.md` и `architecture.md`, пути `verification`
  и `TestContracts` в `event.md`; `proseAllowlist` не трогаем. Та же правка в шаблоне — пункт бэклога, перенос
  обвязки после неё даст один конфликт в этих файлах.
- Учётная запись одна: `seed-admin` с другим адресом отказывает (S5). Заведение — под блокировкой транзакции
  (`pg_advisory_xact_lock`), взятой до поиска по адресу: два запуска разом с разными адресами иначе завели бы две
  учётные записи, а с одним адресом второй ждёт первого и повышает его запись.
- Без подписчиков NATS glob `delivery/nats` в `paths:` правил `events-and-messaging` и `infra-impact` не ложится ни на
  один файл, и гейт `TestRulesAndSkillsLoad` отвергает правило. Из обоих правил форка уходит только эта строка пути,
  тест гейта не меняется; вернуть её — с первым подписчиком (бэклог `rules-nats-paths`).
- `PASSWORD_RESET_MAIL_PAUSE` снимается целиком: поле `config.App`, проверка в `Load`, тест, строки `.env.example` и
  `docs/stack/`. В `init-service/references/prune.md` шаблона из прозы уходят только упоминания этой настройки и её
  теста — четвёртый файл прозы шаблона, правка в форке; `proseAllowlist` не трогаем.
- Проза шаблона, на которой гейт не падает (`docs/reference/architecture.md`, `event.md`, правила
  `domain-architecture` и `sqlc-and-migrations`, `init-service/references/env.md`), в форке не правится: она ждёт
  задачи шаблона — бэклог `template-own-identity-prune`.
- Мутант статуса правила `USER_BUSY` в таблице ошибок `user` снят без замены: правило стоит ради полноты таблицы
  (archtest), но после снятия регистрации его не возвращает ни одна операция, и проверять его нечем. Ослабление
  проверки владелец принял.
- Учётные записи тестов заводятся мимо API: boot-тесты — строкой в базе с хэшем хэшера кита, харнес e2e — строкой с
  копией хэша admin стека, потому что Argon2id харнес не считает. `seed-admin` заводит только admin, а тестам нужны
  `client`.
- Сроки — с гейтом; всего около 5–6 ч.

## Открытые вопросы
—

## Handoff
- `stit-core-app/infra`: из env уходят стрим `verification` (`NATS_JS_STREAM_NAMES=user`) и
  `PASSWORD_RESET_MAIL_PAUSE` — блок в S2; миграция удаляет две таблицы — блок в S3, перед выкаткой проверить, что они
  пусты; `registerUser` снята, учётную запись установки заводит `seed-admin` — блок в S4; `SEED_ADMIN_EMAIL` после
  первого запуска — адрес учётной записи — блок в S5.

## Где мы сейчас
Горизонт: 2–3 часа · масштаб: пачка до трёх шагов.
S1–S5 закрыты: учётные записи тестов заводятся мимо API, домена `verification` и его таблиц нет, регистрации нет,
`seed-admin` с другим адресом отказывает; `make e2e` → PASS (AC5). Стоп после S5: S6 — `/security-review` диффа ведёт
оркестратор, его находки — следующим шагом.
