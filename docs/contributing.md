# Contributing — устройство обвязки, гейтов и версий шаблона

**[META]** Справочник для контрибьютора самого шаблона: как устроена мультиагентная обвязка
(`Claude Code, Codex, Antigravity`), что проверяется детерминированно и как выпускаются версии
`.template/`. Онбординг форка ведёт `/init-service`.

## Что где лежит и когда грузится

| Слой | Где | Когда грузится | Сила |
|---|---|---|---|
| Ядро + роутер | `CLAUDE.md` + симлинк `AGENTS.md -> CLAUDE.md` | всегда на старте сессии | advisory |
| Path-scoped правила | `.claude/rules/*.md` с `paths:` + симлинки `.agents/rules/*.md` | после обращения к файлу под `paths:` (`Read`, `Write`, `Edit`, чтение в Bash); первую запись нового файла не застаёт (процедуры читают правила шагом 0) | advisory |
| Скиллы (процедуры) | `.claude/skills/<name>/SKILL.md` + симлинки `.agents/skills/<name>` | по `description` или вызову `/<name>` | procedural |
| Разрешения и хуки | `.claude/settings.json` + `.claude/hooks/guard-bash.sh` | старт сессии / `PreToolUse(Bash)` | детерминированно |

На холодном старте в контексте только ядро `CLAUDE.md` и описания скиллов; тела правил, скиллов и
`references/` подгружаются по задаче. Ключ области действия правила — строго `paths:` (не `globs:`):
правило без `paths:` грузится в каждую сессию и отклоняется `TestRulesAndSkillsLoad`.

## Цикл одной задачи

```text
запрос → /smartdev (make status, активные планы, переключение в режим)
       → маршрут (CLAUDE.md § Маршрут задачи: triage-failure / plan / scaffold / напрямую)
       → реализация (смена поведения — тест первым; задета инфра-поверхность → /infra-handoff)
       → проверка и чистота (CLAUDE.md § Готово и § Дотошность и гигиена)
       → коммит (Conventional Commits)
```

Активные планы живут в `.claude/plans/<slug>.md`, кандидаты — в `.claude/plans/backlog.md`,
накопитель инфра-изменений до релиза — в `.claude/plans/handoff.md`. Закрытый план удаляется тем же
коммитом (история остаётся в `git log`).

## Кто что enforce'ит

| Механизм | Где | Что держит детерминированно |
|---|---|---|
| git-хуки | `scripts/git-hooks/` (`make setup` ставит `core.hooksPath`) | `commit-msg`: типы Conventional Commits, `subject ≤ 72` символов в любой локали, строка `Review:` у `feat`, `fix` и `chore(template)` (`TestCommitMsgHook`). `pre-commit`: `fmt-check`, `vet`, `lint` и валидация `docs/stack` / `.claude/plans` по снимку индекса в изолированном worktree (`TestPreCommitChecksIndex`). `pre-push`: отсутствие файлов секретов в каждом пушимом коммите (`TestNoSecretFiles`), проверка сообщений новых коммитов, формат аннотации тега `template/v*` (`TestTemplateAnnotation`) и полный `make check` верхнего коммита каждого пушимого ref'а в свежем worktree (`TestPrePushGatesPushedCommit`) |
| `permissions` | `.claude/settings.json` | `deny` блокирует обход хуков (`--no-veri*`, `--no-gpg-sign`, `commit -n`, `hooksPath`, `SKIP_PREPUSH`), разрушительные команды (`push --force`, `reset --hard`, `clean -f`, `rm -rf`, `down -v`, `docker volume rm`), чтение/правку `.env*`, ключей, хуков и сгенерированного кода (`TestGuardWired`). `allow` открывает только чтение и проверочные цели без секции `ask` (`TestAllowReadsOnly`) |
| Хук Bash | `.claude/hooks/guard-bash.sh` | барьер от обхода git-хуков из командной строки сессии (`TestGuardBash`) — см. раздел `guard-bash` ниже |
| Самопроверка обвязки | `internal/archtest/` + `cmd/api/*_test.go` | архитектура слоёв (`archkit`), ссылки и якоря прозы, frontmatter и симлинки правил/скиллов, целостность `.template/`, сборка графа `fx` и живой старт на контейнерах |
| Самозащита гейта | `Makefile` (`check::`), `pre-push`, `TestMain` в `archtest` | `make check` отвергает флаги пропуска и параллельной подмены (`-i`, `-k`, `-n`, `-p`, `-q`, `-t`, `-j`, `--eval`), чужие makefile'ы, `GOFLAGS` и перехват переменных окружения (`TestMakeCheckCannotBeForged`, `TestGateStepsIgnoreShellEnvironment`); `coverage.out` очищается перед прогоном (`TestCheckCoversItsOwnRun`); вызовы `t.Skip*` в `internal/archtest` запрещены до старта тестов |

### guard-bash

Скрипт `.claude/hooks/guard-bash.sh` (`PreToolUse` для `Bash`, корпус проверок —
`internal/archtest/testdata/guard-cases.txt`, `TestGuardBash`) блокирует с кодом `2`:
- флаги обхода хуков (`git commit -n`, `--no-veri*`) и прямую отправку без `pre-push` (`send-pack`,
  `http-push`) — в том числе с кавычками внутри слова, через бинарь `git-*`, через оболочку
  (`sh`/`bash`/`zsh` с `-c`, `-s`, пайпом или heredoc, `eval`, пейджеры `man`) и через git-опции,
  исполняющие команды (`rebase -x`/`--exec`, `submodule foreach`, `bisect run`, `core.editor`);
- упоминание `SKIP_PREPUSH` и `hooksPath`, подстановку `alias.*` и `include*.path`, а также удаление
  или переименование секции `core` конфига git;
- любое обращение к `scripts/git-hooks`, файлам хуков и `.git/config`, кроме явно распознанных команд
  чтения без записи и без исполнения внешних программ.

Барьер защищает от случайного или «удобного» обхода в сессии, но не заменяет песочницу: подстановки
переменных оболочки, скрипты на `python3 -c` или правку через `Edit`/`Write` контролируют
`permissions.deny`, правило `CLAUDE.md` § Сначала спросить и финальный `pre-push` в чистом worktree.
При работе с текстами, где встречаются слова `SKIP_PREPUSH` или `hooksPath`, используй `Read`/`Grep`,
а сообщения коммитов передавай через heredoc или `git commit -F`.

### Самопроверка обвязки

На шаге тестов `internal/archtest` детерминированно сверяет:
- **прозу** (`TestProseReferencesExist`, `TestSectionAnchors`): цели `make`, пути файлов, операции
  `openapi.json`, скиллы, правила, функции `Test*`, ссылки `§` и `#якоря` существуют в индексе git,
  а формула `make check` и список типов коммитов в `CLAUDE.md` совпадают с `Makefile` и `commit-msg`;
- **правила, скиллы и симлинки** (`TestRulesAndSkillsLoad`): валидный frontmatter, непустые `paths:`
  с реальными файлами (с учётом снятых слоёв идентичности и событий у форка), совпадение `name:` с
  каталогом скилла, наличие «Шага 0» у процедур генерации и живые симлинки `AGENTS.md` и `.agents/*`;
- **проводку сервиса** (`TestDomainsAreWired`, `TestBoot`): модули, HTTP- и NATS-входы всех доменов
  подключены в `cmd/api`, kit-миграции графа совпадают с источниками `cmd/migrate`, а обязательные
  переменные задекларированы в `.env.example`;
- **контракт шаблона** (`TestTemplatePaths`, `TestTemplateUpdate`, `TestIdentityPaths`,
  `TestEventsPaths`, `TestPruneNamesIdentityDependents`, `TestCanonicalTemplate`,
  `TestStackValidator`): целостность `.template/{paths,version,identity,events}`, перенос обвязки и
  симлинков в форк, защита канонического репо от случайного `/de-template` и строгость валидатора
  `docs/stack/`.

## Версия обвязки

Форк получает обновления обвязки шаблона трёхсторонним слиянием `make template-update` (процедура —
скилл `/upgrade`).

- **`.template/paths`** перечисляет отслеживаемые файлы и каталоги обвязки шаблона (`CLAUDE.md`,
  `AGENTS.md`, обновляемые правила, хуки, настройки и рабочие скиллы в `.claude/` и `.agents/`,
  `Makefile`, скрипты гейта кроме `scripts/tools/mutants.txt`, `Dockerfile*`, `.golangci.yml`,
  тесты `internal/archtest` кроме `layout_settings_test.go`, справочники `docs/` и `test/stack`).
  Одноразовые скиллы онбординга (`init-service`, `de-template`), планы `.claude/plans/`, память
  `stack-deep-dive/state/` и проектный код в список не входят. Изменения шаблона в коде форка
  перечисляются в разделах `Безопасность` и `Платформа` аннотации тега и забираются по запросу
  (`PATHS='<пути>'`) либо отклоняются (`PATHS=-`) с причиной в теле коммита.
- **`.template/version`** хранит имя тега `template/vX.Y.Z`. Аннотированный тег `template/vX.Y.Z` на
  `HEAD` обязан совпадать с `.template/version` (`TestTemplatePaths`). Первый перенос свежего форка
  идёт от коммита шаблона с деревом первого коммита форка, последующие — от `.template/version`.
- **Выпуск новой версии обвязки** (только с подтверждения владельца, до `make release` образов):
  обновить `.template/version` → закоммитить → создать аннотированный тег
  `git tag -a --cleanup=verbatim template/vX.Y.Z -F <файл>` → отправить `main` вместе с тегом.

Формат аннотации тега проверяется `scripts/tools/template-update.sh --annotation` (`TestTemplateAnnotation`);
пустые разделы опускаются:

```text
template/vX.Y.Z

<вступление прозой — по желанию>

Breaking:
- <что изменилось> → <что форк делает руками>

Гейт:
- <новая или более строгая проверка> → <как привести к ней код форка>

Безопасность:
- <фикс вне путей шаблона — домены идентичности, internal/platform, cmd: что чинит и чем грозит
  без него> → PATHS='<пути>'

Обвязка:
- <правила, скиллы, доки, скрипты — приходят переносом>

Платформа:
- <остальная правка вне путей шаблона: internal/platform, cmd, pkg, конфиги> → PATHS='<пути>'

Как обновиться:
1. <команды переноса по порядку, когда их больше, чем make template-update TO=… PATHS=…>
```

## Course correction

| Задача | Действие |
|---|---|
| Спланировать до правок | `/plan` (файл в `.claude/plans/<slug>.md`) |
| Локально закрыть путь на машине | `.claude/settings.local.json` → `permissions.deny` (не отключая `disableAllHooks`) |
| После двух неудачных попыток фикса | `git restore` / `git stash`, переформулировать гипотезу или спайк через `/plan` |
| Отменить незакоммиченный перенос шаблона | `git restore --source=HEAD --staged --worktree -- .` |

## Что осознанно не делаем

Обоснования зафиксированы в `docs/reference/architecture.md` § Non-goals: без неуправляемого роя
агентов внутри репо, без раздутого `CLAUDE.md` (> 200 строк), без vector-DB поверх кода и без
кастомных обёрток редактирования файлов.

## Troubleshooting

| Симптом | Причина и решение |
|---|---|
| Скилл не срабатывает по намерению | проверь `description` во frontmatter (ключевой сценарий в начале, объём ≤ 1536 символов) |
| Правило не подгрузилось до записи нового файла | path-scoped правило включается после первого касания файла под `paths:`; процедуры генерации читают правило через `Read` шагом 0 |
| Коммит отклонён `commit-msg` | сверь тип из `CLAUDE.md` § Git workflow, длину `subject ≤ 72` и наличие строки `Review:` в теле `feat`, `fix` и `chore(template)` |
| Падает `make gen` или `make gen-check` | проверь SQL-схему для `sqlc`, запусти `make gen` после смены интерфейсов или HTTP-операций (`openapi.json`) и добавь новые моки в `git add` |
| `golangci-lint` не найден или выдаёт старый кеш | установи закреплённые инструменты через `make setup`; при фантомных путях очисти `.cache/golangci-lint` |
| Падает `make plan-check` или `make validate-stack-docs` | сверь обязательные секции и frontmatter по `/plan` (`references/plan-template.md`) или `docs/stack/README.md` |
