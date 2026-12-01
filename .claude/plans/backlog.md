# Backlog

Кандидаты в работу, ещё не взятые в план: `- **<id>** — что и зачем. Триггер: когда браться.` Форма и жизненный
цикл — skill `/plan`.

- **layer-tools-image** — в образе бэкенда Python 3.11+ с PyYAML и jsonschema, git, Chromium и утилиты слоя: собрать
  читаемый `.md` слоя и напечатать PDF. Образ — не distroless, работает с UID человека, `HOME` доступен на запись, git
  понимает маску `/*` в `safe.directory` (её задаёт установка). Код из папки проекта сервис не запускает, после
  правки правил слоя нужен новый образ. Открыто (`state/service.md`): как утилита попадает в образ, как сверять её
  версию с форматом файлов, нужен ли git — коммит делает человек или его агент. Контракт — INFRA-HANDOFF. Триггер: до
  первого выпуска установки.
- **seed-admin-image** — добавить `cmd/seed-admin` в образ `backend` вторым бинарём: первый запуск установки заводит
  им учётную запись, а в образах его нет. Compose установки ждёт там `/seed-admin`. `Dockerfile` принадлежит шаблону,
  его обновления сводятся с этой правкой. Контракт образа — INFRA-HANDOFF. Триггер: до первого выпуска установки,
  удобнее вместе с `layer-tools-image`.
- **ghcr-images** — образы для установки: GHCR, linux/amd64 и linux/arm64. `make release` собирает только linux/amd64
  и отправляет образы в registry хоста `origin`. Правка `scripts/release.sh` — «сначала спросить», публикация —
  отдельным решением. Триггер: до первого выпуска установки.
- **cookie-host-prefix** — подмена и утечка cookie входа. Страница соседнего адреса ставит свою cookie с `Domain`
  родителя — о ней решения нет. На `localhost` cookie общие для всех портов — для первого выпуска это принято
  (`SECURITY.md`). Проверка `Origin` обоих случаев не видит. Префикс `__Host-` запрещает `Domain`, но не порт:
  проверить в Chrome и Firefox его и отдельное имя установки. Смена имён cookie — breaking для клиентов и dev без
  `Secure`. Триггер: до первой установки, которую открывают по домену; для `localhost` — после первого выпуска.
- **template-update-base** — первый перенос обвязки шаблона, `PATHS` — по шагу 2 скилла `/upgrade`:
  `make template-update TO=template/vX.Y.Z FROM=be4f47b234f3c8b14182144be75448eb9fdfa95a PATHS='<пути>'`.
  Без `FROM` базой молча станет `template/v1.6.0`, и перенос повторит правки, которые в форке уже есть. После первого
  переноса `.template/version` — новый тег, дальше `FROM` не нужен. Триггер: первый тег шаблона новее
  `template/v1.6.0`.
- **template-own-identity-prune** — в шаблоне `go-backend-template` гейт и проза для своей идентичности без
  `verification` и регистрации: проза не называет их пути, тесты и операции живыми образцами (`plan-template.md`,
  `architecture.md`, `event.md`, `init-service/references/{prune,env}.md`, правила `domain-architecture` и
  `sqlc-and-migrations`), а glob'ы `delivery/nats` в `paths:` правил `events-and-messaging` и `infra-impact` не
  требуют подписчика; либо гейт сверяет их, как у `identity: external`. Форк правит у себя то, что роняет гейт,
  перенос обвязки даст в этих файлах один конфликт. Триггер: задача шаблона.
- **template-harness-line-length** — в шаблоне `go-backend-template` комментарий над `E2E_ORIGIN` в
  `test/client/http.py` (из `e31f1c7`) длиннее 100 символов: `make e2e` падает на ruff харнеса до стека. Форк
  его перенёс, в шаблоне — той же задачей, что `template-own-identity-prune`. Триггер: задача шаблона.
- **harness-client-password** — клиенты e2e `user` и `other_user` входят паролем admin стека: харнес копирует его хэш
  (`Pg.insert_user`), потому что Argon2id не считает. Свой пароль клиентов — хэш Argon2id в харнесе, новая
  зависимость `test/requirements.txt`. Триггер: тесту нужен пароль клиента, отличный от пароля admin.
- **client-role** — роль `client` и колонка `users.email_verified` остаются, хотя завести `client` в сервисе нечем, а
  адрес не подтверждается: вопрос — в `state/auth.md` стека; снять — миграция с проверкой ролей и правка тестов,
  около 2–3 ч. Триггер: решение по ролям продукта.
- **rules-nats-paths** — вернуть строку пути `delivery/nats` в `paths:` правил `.claude/rules/events-and-messaging.md`
  (`internal/domain/*/delivery/nats/**`) и `.claude/rules/infra-impact.md` (`**/delivery/nats/**`): без подписчика гейт
  `TestRulesAndSkillsLoad` её не пускает. Шаблон — задачей `template-own-identity-prune`. Триггер: первый подписчик
  NATS.
- **idempotency-session-scope** — ключ идемпотентности httpkit — `sub`: сессии агента и человека одной учётной
  записи делят ключи, и повтор ключа из другой сессии получит сохранённый ответ без своей записи аудита и метки.
  Хранилища идемпотентности в графе `cmd/api` нет. Триггер: подключение `httpkit.WithIdempotencyStore`.
- **migrate-order-check** — в `make check` нет прогона `cmd/migrate up` с настоящими миграциями на чистой базе:
  порядок «киты, затем приложение», на который опирается `0009_agent_sessions`, проверяют только стек `make e2e` и
  `make e2e-smoke` релиза. Триггер: правка `cmd/migrate` или следующая миграция со ссылкой на таблицу кита.
- **agent-mark-refresh-race** — обновление читает метку отдельным запросом после `Rotate`: если очистка кита удалит
  сессию между ними (граница `SESSION_ABSOLUTE_TTL`, миллисекунды), один access-токен уйдёт без метки. Закрыть —
  `AgentSessions.Exists` отличает «сессии нет» от сессии человека. Триггер: метка начинает решать права.
- **template-agent-mark** — метки входа агента нет в шаблоне `go-backend-template`: таблица метки сессии, claim
  `agent`, `identity.AgentAudit`. Перенос обвязки её не трогает. Триггер: второй проект на шаблоне, где агент
  пользователя шлёт запросы в API.
