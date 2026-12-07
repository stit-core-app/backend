# Гайд для агентов

Go HTTP-бэкенд стандарта `stit-core` на шаблоне `go-backend-template`: `huma/v2` + `chi` + `pgx/v5` +
`sqlc` + `uber/fx` + киты `golibinfra`.

Этот файл (`CLAUDE.md` и симлинк `AGENTS.md -> CLAUDE.md`) — операционное ядро и роутер для всех
ИИ-агентов (`Claude Code, Codex, Antigravity`). Детали — в `docs/`, контекстные правила — в
`.claude/rules/` (`.agents/rules/`), процедуры — в `.claude/skills/` (`.agents/skills/`). Карта
документации — `docs/README.md`. Правило подгружается после первого обращения к файлу под его
`paths:` (`Read`, `Write`, `Edit`, чтение в Bash), поэтому первую запись нового файла не застаёт:
процедура, которая пишет код, сначала читает свои правила через `Read` (шаг 0).

## Точка входа

- **Как сюда попадают.** Основной путь — из корня проекта `~/git/<org>/`: сессия корня (или её
  фоновый агент) приходит сюда с задачей или фазой программы хаба `<org>/infra` и работает обвязкой
  этого репо; обратно уходят образы в реестре (`/release`), блок `INFRA HANDOFF` и дифф на ревью.
  Прямой заход (сессия в папке репо) работает той же обвязкой. Карта — `docs/reference/ecosystem.md`.
- **`/smartdev`** — точка входа сессии: сводка состояния (`make status`), активный план, бэклог и
  переключение в нужный режим. Запускай в начале сессии и после `/clear`.
- **Онбординг форка** — `/init-service`, планом: стек (`/stack-deep-dive`) → `/de-template` → свои
  домены (`/scaffold`) → срез доменов идентичности (`docs/stack/auth.md`).

## Маршрут задачи

Маршрут — первая подходящая строка сверху; `/smartdev` выбирает по этой же таблице.

| Задача | Маршрут | Пример |
|---|---|---|
| Упало или баг | `/triage-failure`: воспроизводящий тест → фикс до первопричины, одним коммитом | красный `make check`, 500 вместо 409 |
| Больше одного коммита; breaking API или события; миграция с эффектом (§ Границы); вход, сессии, токены; права платформы (`pkg/policy`, `authgate`; `policy.go` домена — часть блока); фаза программы хаба | `/plan` — план в `.claude/plans/`, его шаги идут по этой же таблице | домен по артефакту `strategy` со своим API и событиями |
| Новый блок в один коммит: домен, ручка, событие, миграция, поле, env, порт, job | `/scaffold`, вариант по блоку | «добавь колонку `phone` в `users` и поле в ответ» — вариант `field` |
| Правка существующего в один коммит | напрямую; меняется поведение — сначала тест | переименование, правка запроса, текст доки |

Операции — релиз (`/release`), обновление `golibinfra` и обвязки (`/upgrade`), онбординг
(`/init-service`) — ведёт свой скилл мимо таблицы.

## Готово

Заявление «готово» и коммит — только когда:
- `make check` → `✓ check clean`: CI нет, этот гейт (его же гоняет `pre-push`) — единственная
  проверка изменения;
- дифф ревьюит принимающая сторона — пользователь или хаб: `/code-review`, а вход, сессии, токены,
  права (`policy.go`, `pkg/policy`, `authgate`), секреты и миграции — ещё `/security-review`; находки
  исправлены или отклонены с причиной. Агент без собеседника ревью не запускает: коммитит и отдаёт ей
  дифф. След — строка `Review: <кто или чем> — <итог>` в теле коммита (у `feat`, `fix` и
  `chore(template)` её требует хук `commit-msg`) или в «Сделано» шага плана:
  `Review: /code-review — находок нет`, у агента без собеседника —
  `Review: принимает хаб (infra:<slug>) — дифф отдан, ревью не проводилось`;
- сменилась конвенция — правило, скилл, reference и доки о ней обновлены тем же коммитом;
- задета инфра-поверхность (§ Границы) — блок `INFRA HANDOFF` оформлен (`/infra-handoff`).

## Дотошность и гигиена

- **Глубокое мышление до действий.** Краткость относится только к ответам человеку, никогда — к
  внутреннему размышлению (`thinking`): перед планом, выбором архитектуры, правкой кода, командами и
  делегированием субагентам прокручивай систему целиком — альтернативы, контрпримеры, гонки
  транзакций, бюджеты таймаутов и краевые случаи до полной непротиворечивости.
- **Живой рантайм и граничные режимы.** Не останавливайся на первой правдоподобной гипотезе или
  формально зелёной компиляции: проверяй реальный процесс и граничные условия — холодный старт и
  остановку графа `fx`, пустые и невалидные поля (NUL, Unicode-пробелы, переполнение длины), отмену
  `ctx`, фоновые джобы `timerkit`, повторную доставку событий и конкурентные транзакции.
- **Сверка сквозь все слои до первопричины.** Перепроверяй контракты через весь контур (`../strategy`
  ↔ домен ↔ SQL и миграции ↔ HTTP и `openapi.json` ↔ конфиг и `.env.example` ↔ контейнер с явным
  `mem_limit` и `zram` `zstd` на VPS в Compose хаба ↔ запущенный процесс и логи), раскручивая сбои до
  корневой причины и подтверждая фактический эффект после правки.
- **Чистота архитектуры, логов и ресурсов.** При замене решения удаляй мёртвый код, пустые слои,
  устаревшие конфиги и закрытые планы тем же коммитом; ручные хотфиксы по SSH мимо Git, `strategy/`
  и `infra/` запрещены. Перед закрытием задачи проверяй логи на отсутствие тихих `WARN`, `ERROR` и
  ретраев, а временные файлы, пробные стенды, контейнеры и отработанные `git worktree` гарантированно
  убирай за собой.

## Проектирование первично, код вторичен

DDD-артефакты доменов живут в соседней рабочей копии `../strategy` (форк
`business-strategy-template`): `docs/projects/<slug>/services/<svc>/domains/<ctx>/`; артефакты стека
— в `docs/stack/`. Код пишется строго по ним, не наоборот. `auth`/`user`/`verification` — эталонные
домены идентичности: при `identity: own` остаются (целиком или без `verification` и брокера, если
продукту не нужна почтовая верификация), при `identity: external` в `docs/stack/auth.md` их удаляет
prune. Проза ссылается на них как на образцы; после prune образец берётся из истории до удаления
(`git log --diff-filter=D -1 -- <путь>` → `git show <коммит>^:<путь>`) или из тега `.template/version`.

## Команды

Единый интерфейс `make <verb>` (`make help`; скрипты `scripts/tools/*` напрямую не вызывай).
Concise-by-default: `FORMAT=detailed`/`VERBOSE=1` — полный вывод, `PKG=./x/...` — пакет; `make check`
их игнорирует. `make check` = fmt-check + vet + lint + migrations-check + test-int (юнит +
integration, нужны Docker и python3 — на нём раннер мутаций) + build (`./...` без тегов, как образ) +
gen-check + cover-check (покрытие профиля test-int 100% по `internal/` и `pkg/`, непокрываемое — список
`cover.sh`; функций без тестов нет и в `cmd/`, кроме `main`). Версии `gofumpt`, `golangci-lint`,
`sqlc`, `mockery` и `govulncheck` закреплены в `scripts/tools/versions.sh` (`make setup`).
`make gen` — регенерация `sqlc`, `mockery` и `openapi.json`. `make mutate` — мутационный прогон вне
гейта; новая логика пополняет `scripts/tools/mutants.txt` тем же коммитом (rule `tests-pipeline`).

## Карта: где что

| Тема | Где |
|---|---|
| Архитектура, слои, порты и адаптеры, события, non-goals | `docs/reference/architecture.md` + rule `domain-architecture` |
| Логирование (`logkit.Logger`, без токенов и PII) | `CLAUDE.md` § Стиль кода + rule `domain-architecture`; артефакт стека — `docs/stack/_templates/observability.md` |
| Выпуск образов, handoff, откат | `docs/reference/release.md` + skill `/release` |
| Обновления: `golibinfra` и обвязка шаблона (`.template/`) | skill `/upgrade` + `docs/contributing.md § Версия обвязки` |
| Экосистема, контракт с хабом `<org>/infra` | `docs/reference/ecosystem.md` |
| Тесты, моки, TDD, мутации, e2e | rule `tests-pipeline` + `test/README.md` |
| Миграции и `sqlc` | rule `sqlc-and-migrations` + skill `/scaffold` (вариант `migration`) |
| Outbox, подписчики NATS, фоновые задачи | rule `events-and-messaging` |
| Проектирование доменов и маппинг в Go | `../strategy` (skill `/domain-deep-dive`) + `docs/reference/domain-mapping.md` |
| Артефакты стека (8 kinds, вход `/de-template`) | `docs/stack/README.md` + skill `/stack-deep-dive` |
| Устройство обвязки `.claude/` и `.agents/`, troubleshooting | `docs/contributing.md` |

## Стиль кода (инварианты)

- **gofumpt** обязателен (`make fmt` — вместе с порядком тегов `tagalign`).
- **golangci-lint** (`.golangci.yml`): логи — только `logkit.Logger`, не `fmt.Print*`/`log.*`/
  `print(ln)`/`slog.*`/`os.Stdout`/`os.Stderr` (`forbidigo`); `errcheck` (включая `_ = f()`), `gosec`
  и остальные — по конфигу. `//nolint` — ослабление гейта (§ Границы): только с именем включённого
  линтера и причиной (`nolintlint` и `archtest`).
- **Раскладка.** Бизнес-код — только `internal/domain/<d>/` (rule `domain-architecture`); клей
  платформы — `internal/platform/`; `pkg/` — чистые правила и типы этого сервиса (`policy`, `paging`,
  `outcome`) и сгенерированные клиенты (перечень `pkgPackages` в `layout_settings_test.go`); входы —
  `cmd/`; тестовая обвязка — `internal/testkit/` и `internal/archtest/`. Хартия —
  `docs/reference/architecture.md` § Каталоги.
- **archtest** (`internal/archtest`, `//nolint` на него не действует) — машинно держит границы слоёв
  и доменов (`archkit`, `TestLayout`), таблицы ошибок, вызовы `policy`, детерминизм, ссылки прозы,
  правила, скиллы и симлинки. Перечень проверок — комментарий пакета в
  `internal/archtest/archtest_test.go`.
- Ошибки — обёртка `%w` + `errors.Is`/`errors.As`; sentinel-ошибки живут только в `errors.go` домена.
- Комментарии — короткие и только про WHY (rule `comments`).
- **Не городить велосипеды**: нужен общий примитив — сначала `README.md` `golibinfra` § Киты версии
  из `go.mod` (`go list -m -f '{{.Dir}}' git.stit.tech/stit-core/golibinfra`), затем README кита; нет
  нужного — выпуск в `golibinfra` → тег → `/upgrade` (`docs/reference/architecture.md § Граница с golibinfra`).

## Git workflow

- **Conventional Commits** (`scripts/git-hooks/commit-msg`): типы `feat|fix|refactor|docs|test|chore|meta`,
  формат `<type>(<scope>)?: <subject>`, `subject ≤ 72` символов; у `feat`, `fix` и `chore(template)` в
  теле обязательна строка `Review:` (§ Готово); системные сообщения git (`Revert "…"`,
  `fixup!`/`squash!`) проходят.
- **Линейная история в `main`**; `pre-push` гонит `make check` верхнего коммита каждого пушимого
  ref'а в свежем worktree, обходы хуков блокирует `.claude/hooks/guard-bash.sh`.
- git-хуки подключает `make setup` (`core.hooksPath=scripts/git-hooks`). Выпуск образов — `/release`.

## Границы

### Делать всегда
- **Тронул инфра-поверхность** (таблица rule `infra-impact`: обязательный env или секрет; миграция с
  эффектом; межсервисный subject; breaking API; контракт `Dockerfile*`; сетевой порт; runtime-dep в
  `go.mod`) → до коммита оформи блок `INFRA HANDOFF` в отчёт хабу (или пользователю) и тем же
  коммитом запиши в `.claude/plans/handoff.md` (skill `/infra-handoff`).
- Запускай `make gen` после правки `queries/`, `migrations/`, интерфейсов из `.mockery.yml` или
  HTTP-операций.

### Сначала спросить
- `migrations/` (skill `/scaffold`, вариант `migration`), `pkg/policy`, `internal/platform/authgate/`,
  `go.mod`/`go.sum`, `git tag -a` / `make release`.
- Ослабление гейта (`//nolint`; правка `Makefile`, `scripts/`, `.golangci.yml`, `internal/archtest`,
  `.claude/settings*.json`, `.claude/hooks/`, уменьшающая объём проверок) — только по явной просьбе
  владельца.
- Агент без собеседника (фаза программы хаба): пункт этого списка, которого нет в задании или плане
  хаба, не выполняй — вынеси вопрос в отчёт хабу и в «Открытые вопросы» плана.

### Не делать никогда
- Обходить хуки и гейт (`--no-verify`, `git commit -n`, `SKIP_PREPUSH`, подмена `core.hooksPath`,
  алиасы, `send-pack`, правка хуков, подставной makefile или флаги `make check`). Коммитить или
  читать в транскрипт `.env`, `.env.local`, `*.pem`, `*.key` (в репо живут только `*.example`).
- Править сгенерированный код руками (`internal/domain/*/infra/postgres/db/*.go`, `**/mocks/*.go`) —
  только `make gen`.
- Использовать теги `:latest`/`:edge`/lightweight или выполнять выкатку (`make bump`, `make ship`,
  `ssh`) из этого репо — деплой идёт только через хаб `<org>/infra`; после `make release` — STOP.
- Молча отступать от маршрута, правил, скиллов или согласованного плана.

## Forward-only

Любой текст в репо описывает только текущее устройство, без хроники «было/стало» (история — в
`git log`). Полное правило — `.claude/rules/forward-only.md`.
