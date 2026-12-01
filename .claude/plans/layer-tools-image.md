---
status: in-progress
parent: —
blocked-by: —
---

# layer-tools-image — утилита слоя КПО и seed-admin в образе бэкенда

## Цель
Образ `backend` несёт утилиту слоя КПО шаблона стратегии и `/seed-admin`: сервис проверяет файлы карт той же
программой, что и скилл слоя в стратегии, а установка из образа заводит учётную запись. Шаг готовит S4 плана
`onboarding` — загрузку карт из файлов.

## Контекст
- Утилита — `xpm.py` скилла `xpm-deep-dive` шаблона `business-strategy-template` и общая проверка файлов контекста
  `context.py` (`method-context`) со своими схемами. Раскладка
  `<корень>/{xpm-deep-dive,method-context}/{scripts,schemas}` обязательна: `xpm.py` ищет соседа и свои схемы по ней;
  корень репозитория стратегии — всегда `--repo`.
- Python 3.11 и новее, проверено на 3.13; пакеты — PyYAML и jsonschema с зависимостями (`requirements.txt` утилиты),
  PyYAML и rpds-py — бинарные колёса под минорную версию Python.
- Команды: `check --json --repo <форк> <карта>` — находки списком JSON; `index --json` — адреса элементов; `rules
  --json`; `selftest` — фикстуры и пример. Коды выхода: 0 — ошибок нет, 1 — ошибки или файл не проходит схему, 2 —
  ошибка вызова или окружения. `build`, `new` и `prep-pdf` пишут в форк или зовут Chromium — сервис их не зовёт.
- Окружение вызова: `HOME` задан (утилита зовёт `Path.home()` при импорте), `XPM_NOVENV=1` и `CONTEXT_NOVENV=1`; сети,
  git и записи в форк у `check`, `index` и `rules` нет.
- Номер формата — `const` схем утилиты: `xpm: 4`, `xpm-prep: 3`, `context: 1`. Совместимая правка схем номер не
  поднимает: форк на шаблоне 2.0.0 и утилита 2.1.3 при тех же номерах — разные схемы подготовки.
- `Dockerfile` принадлежит шаблону (`.template/paths`): перенос обвязки даст конфликт в стадиях и строках `FROM` —
  решать в пользу своего образа. Гейт держит `TestImagesPinned` (digest у каждого `FROM`) и
  `TestReleaseBuildForwardsSSHAgent` (один `go mod download` с ssh-mount). `Dockerfile.migrate` не меняется.
- `make e2e` собирает не `Dockerfile` релиза, а `test/stack/Dockerfile.local` — distroless static с бинарями с хоста.
- Установка `stit-core-app/infra` уже ждёт в образе `/app` и `/seed-admin`, задаёт `HOME=/tmp`, UID человека и
  `PROJECTS_DIR`.

## Не входит
- Печать PDF (Chromium) и git в образе.
- Образы в GHCR, сборка linux/arm64 в `make release`, push, теги и выпуск образа — бэклог `ghcr-images`.
- Паспорт инфры `stit-core-app/infra` (строка о Chromium в образе) — отдельной правкой инфры.
- Утилиты других методов (КРИ, КГ, SWOT).
- Правила `.claude/rules/`, скиллы, тесты гейта и `proseAllowlist`; `go.mod`, миграции, `authgate`, `pkg/policy`.

## Критерии приёмки
- [x] **AC1** — копия утилиты в репо совпадает с тегом шаблона и со своим списком хэшей, правку руками ловит проверка;
  утилита копии проходит самопроверку. Проверка: `bash layer-tools/sync.sh --check` → OK; `python3 -I
  layer-tools/xpm-deep-dive/scripts/xpm.py selftest` → «ок»
  - Подтверждено: `bash layer-tools/sync.sh --check` → `OK: копия утилиты слоя = manifest.json (тег v2.1.3, файлов
    17), замок = requirements.txt`, с клоном шаблона — ещё «файлы = тегу шаблона»; правка файла, лишний файл и чужой
    пин замка в копиях → FAIL, код 1; `python3 -I layer-tools/xpm-deep-dive/scripts/xpm.py selftest` → «ок»
- [x] **AC2** — образ `backend` из `Dockerfile` релиза: база distroless python3 nonroot по digest, `/app`, `/seed-admin`
  и утилита в `/opt/layer-tools`; в образе утилита отвечает, `/seed-admin` стартует. Проверка: `docker buildx build
  --ssh default --platform linux/amd64` без push → ок; `docker run --rm --user 1000:1000 -e HOME=/tmp --entrypoint
  /usr/bin/python3 <образ> -I /opt/layer-tools/xpm-deep-dive/scripts/xpm.py rules --json` → код 0; `check` примера →
  код 0; `/seed-admin` без env → код 1 и лог
  - Подтверждено: `docker buildx build --ssh default --platform linux/amd64 --load` → код 0, `selftest` стадии `layer`
    → «ок», образ 110757155 байт; `rules --json` → код 0, 53 правила; `check --json` и `index --json` примера на
    учебном форке (`--read-only`, форк только на чтение) → код 0, вывод = эталонам `testdata` байт в байт;
    `/seed-admin` без env → код 1, лог `starting` и `SEED_ADMIN_EMAIL, SEED_ADMIN_PASSWORD are required`;
    `/bin/sh` в образе нет. linux/arm64 не собран
- [x] **AC3** — сервис зовёт утилиту без shell, с пределами и явным окружением, а формат файлов форка, которого
  утилита не знает, — отказ `ErrFormatVersionMismatch` до запуска. Проверка: `make test
  PKG=./internal/platform/layertool/...` → PASS на подставной утилите и эталонах; `make check` → `✓ check clean`
  - Подтверждено: `make test PKG=./internal/platform/layertool/...` → PASS: подставная утилита — тестовый бинарь;
    аргументы, рабочая папка и окружение из четырёх переменных — как задано; коды 0, 1 и 2, не JSON, лишнее поле,
    чужая тяжесть, предел stdout и stderr, таймаут, нет Python; форк и карта вне папки проектов и по ссылке наружу;
    схемы `v2.1.3` и `v2.0.0` приняты, другой номер, правка, нет схемы — `ErrFormatVersionMismatch`; покрытие пакета
    100 %; мутации LT01–LT21 убиты; `make check` → `✓ check clean`
- [x] **AC4** — стек e2e — на базе образа релиза с утилитой и учебным форком. Проверка: `make e2e` → 16 passed
  - Подтверждено: `make e2e` → `16 passed in 32.73s`, ruff и mypy харнеса — OK; `docker compose config` стека: migrate
    собирает `test/stack/Dockerfile.service`, у api — `PROJECTS_DIR=/projects` и `test/fixtures/strategy` только на
    чтение в `/projects/strategy`
- [x] **AC5** — документы и передача — по коду. Проверка: блок INFRA-HANDOFF о контракте образа — в `handoff.md` тем
  же коммитом, что `Dockerfile` (`git show --stat bb3b8c9` → `Dockerfile` и `.claude/plans/handoff.md`; Infra-touch
  `make status` смотрит только незакоммиченное); `docs/stack/`, `docs/reference/` и бэклог — по коду; `/code-review` и
  `/security-review` — находки исправлены или отклонены с причиной; `make check` → `✓ check clean`
  - Подтверждено: `git show --stat bb3b8c9` → `.claude/plans/handoff.md`, `Dockerfile` и ещё два файла; блок дополнен
    тем же коммитом, что снимок форка и права утилиты в образе; ревью кода и безопасности отдельным агентом — high 0,
    medium 1, low 12: M1, L1–L9, L11, L12 исправлены, L10 и сверка копии в гейте — бэклог при закрытии плана, регистр
    ключей JSON — отклонён с причиной; `make mutate` LT01–LT45 → убиты все; `make check` → `✓ check clean`

## Шаги
### Копия утилиты и образ
- [x] **S1** — 30 мин: план `layer-tools-image` заведён, решения шага записаны
  - Проверка: `make plan-check` → OK · Зависит от: —
  - Сделано: цель, критерии AC1–AC5, шаги S1–S6 и решения шага; `make plan-check` → OK; `make check` →
    `✓ check clean`
- [x] **S2** — 60 мин: папка `layer-tools/` — файлы утилиты из тега `v2.1.3`, `manifest.json`, замок пакетов с хэшами,
  `sync.sh` с ключом `--check`, свой README; эталоны `check --json` и `index --json` примера — в `testdata` пакета
  `internal/platform/layertool`
  - Проверка: `bash layer-tools/sync.sh --check` → OK; `python3 -I layer-tools/xpm-deep-dive/scripts/xpm.py selftest`
    → «ок»; `make check` → `✓ check clean` · Закрывает: AC1 · Зависит от: S1
  - Сделано: 17 файлов утилиты из тега `v2.1.3` (`5725b65`); `manifest.json` — sha256 файлов, номера `xpm` 4,
    `xpm-prep` 3, `context` 1 и отпечатки схем тегов от `v2.0.0`; `requirements.lock` — 7 пакетов с хэшами колёс;
    `sync.sh` с ключами `--lock` и `--check`; README; эталоны `clinic-check.json` и `clinic-index.json` (код 0);
    `sync.sh --check` → OK; `selftest` → «ок»; `make check` → `✓ check clean`
- [x] **S3** — 90 мин: `Dockerfile` — `/seed-admin` вторым бинарём, стадия `layer` (пакеты по хэшам под
  `TARGETPLATFORM`, `selftest`, байткод), финал — distroless python3 nonroot по digest; блок INFRA-HANDOFF о контракте
  образа — в `handoff.md`
  - Проверка: `make check` → `✓ check clean`; пробная сборка linux/amd64 и `docker run` из AC2 · Закрывает: AC2 ·
    Зависит от: S2
  - Сделано: `Dockerfile` — `/seed-admin` вторым `go build`, стадия `layer` на `python:3.13-slim-trixie` по digest,
    финал — `gcr.io/distroless/python3-debian13:nonroot` по digest; пакеты — в
    `/usr/local/lib/python3.13/dist-packages` (он в `sys.path` базы), утилита — в `/opt/layer-tools`; блок
    INFRA-HANDOFF — в `handoff.md`; проверки AC2 прошли на linux/amd64; `make check` → `✓ check clean`
### Вызов из сервиса
- [x] **S4** — 90 мин: пакет `internal/platform/layertool` — запуск, пределы и коды выхода, чтение `manifest.json`,
  сверка схем форка → `ErrFormatVersionMismatch`, тесты на подставной утилите и эталонах, блоки `mutants.txt`
  - Проверка: `make check` → `✓ check clean`, покрытие 100 % · Закрывает: AC3 · Зависит от: S2
  - Сделано: `layertool.New` — `manifest.json` копии и папка проектов; `Check` — `check --json` подпроцессом без shell:
    Python `-I -B`, окружение из четырёх переменных, рабочая папка — форк, таймаут 30 с, stdout до 8 МиБ, stderr до
    64 КиБ, строгий JSON; код 1 — находки и `ErrLayerCheckFailed`, иначе `ErrLayerUtilityFailed`; `VerifyFork` —
    номера и отпечатки схем форка; `//nolint:gosec` G204 с причиной — линтер сработал; мутации LT01–LT21 убиты;
    `make check` → `✓ check clean`
- [x] **S5** — 45 мин: стек e2e на базе релиза — `test/stack/compose.service.yml` и `test/stack/Dockerfile.service`,
  учебный форк смонтирован как `PROJECTS_DIR`
  - Проверка: `make e2e` → 16 passed; бинари и проверка здоровья на новой базе работают · Закрывает: AC4 · Зависит
    от: S3
  - Сделано: `Dockerfile.service` — база и стадия `layer` образа релиза, бинари с хоста; `compose.service.yml` —
    сборка migrate по нему, `PROJECTS_DIR` и учебный форк у api; форк `test/fixtures/strategy/` (пример клиники,
    подготовка, схемы) пишет и сверяет `sync.sh`, эталоны `testdata` сняты по нему; `make e2e` → 16 passed;
    `make check` → `✓ check clean`
- [x] **S6** — 45 мин: документы, бэклог и передача — `docs/stack/{service,dependencies,auth}.md`, `state/service.md`,
  `docs/reference/{release,architecture}.md`; бэклог — снять `layer-tools-image` и `seed-admin-image`, завести
  `layer-pdf`; блок INFRA-HANDOFF шага S3 — дополнить по коду вызова (`PROJECTS_DIR`); `/code-review` и
  `/security-review`
  - Проверка: проверки AC5 · Закрывает: AC5 · Зависит от: S3, S4, S5
  - Сделано: документы — по коду; бэклог — `layer-pdf`, в `ghcr-images` — linux/arm64; по ревью: `Check` сверяет схемы
    и зовёт утилиту на снимке файлов форка — `os.Root`, только обычные файлы, 4 МиБ на файл и 32 МиБ на снимок, снимок
    убирается; схемы читаются с пределом 1 МиБ; вывод строже, находка другой карты — отказ; `New` проверяет папки,
    таймаут и пределы; права утилиты в образе — явно; байткод вне контекста сборки, `sync.sh --check` видит ссылки и
    байткод; тест стадии `layer` двух Dockerfile; блок INFRA-HANDOFF шага S3 — снимок, `/proc/1/environ`, группа не
    0; мутации LT01–LT45 убиты; `make check` → `✓ check clean`

## Решения
- Утилита — копией в репо, папка `layer-tools/`: файлы из тега шаблона (`git show`), `manifest.json` — тег, коммит,
  sha256 файлов, номера форматов и отпечатки схем прежних тегов; замок пакетов с хэшами; `sync.sh` переносит тег и
  сверяет копию (`--check`). Исходник — в диффе бэкенда, сборка и e2e не ходят к шаблону, тесты видят ту же утилиту, что
  образ. Отклонены: сборка из тега шаблона в стадии `Dockerfile` (сеть к git-хосту на каждой сборке, тег
  перевешивается, эталоны снимать неоткуда) и образ утилит шаблона с `COPY --from` (выпуска образов у шаблона нет).
  Вернуться к образу утилит — когда в образ пойдёт утилита второго метода.
- В копию не входят README, `SKILL.md`, `references/`, `install.sh` скилла и фикстуры `method-context`: их ссылки ведут
  в репо стратегии (отказ `TestProseReferencesExist`), а `selftest` их не читает. Копия — вне `.claude/skills/`: там
  Claude Code подхватил бы её как скилл. README копии — свой.
- База — `gcr.io/distroless/python3-debian13:nonroot` по digest: Python 3.13 — версия, на которой утилиту проверяли;
  нет shell и пакетного менеджера; nonroot. Тег есть для linux/amd64 и linux/arm64, запасной `python3-debian12` с
  Python 3.11 не нужен.
- Пакеты — стадия `layer` на `python:3.13-slim-trixie` по digest на платформе сборки: `pip install --require-hashes
  --only-binary=:all:` под `TARGETPLATFORM`, `selftest` на пакетах платформы сборки, байткод `unchecked-hash` — в образе
  папки только на чтение. Утилита при сборке не качается: она в контексте сборки.
- Сверка версий (S4): Go до запуска утилиты сверяет номера форматов и отпечатки схем форка с `manifest.json`. Номер
  другой → `ErrFormatVersionMismatch`; номер тот же, отпечаток свой или прежнего тега → дальше; отпечаток незнакомый →
  `ErrFormatVersionMismatch`: правила слоя в стратегии новее приложения или изменены, нужна новая версия приложения.
  Одних номеров мало — см. «Контекст».
- git и Chromium в образ не входят: коммит в папке проекта делает человек или его агент, печать PDF придёт вместе с
  функцией PDF.
- `/seed-admin` — вторым бинарём того же образа и тем же шагом: установка заводит им учётную запись из образа.
- e2e (S5) — своим расширением стека `test/stack/compose.service.yml` с `test/stack/Dockerfile.service` на той же базе
  и стадии `layer`: `make e2e` не собирает `Dockerfile` релиза, его проверяет пробная сборка S3.
- linux/arm64 не проверен: у buildx этой машины нет эмуляции arm64, пробная сборка — только linux/amd64. Сборка arm64 и
  публикация — бэклог `ghcr-images`.
- Вызов утилиты (S4) — `exec.CommandContext` с аргументами-переменными: если сработает gosec G204, `//nolint:gosec` с
  причиной — «да» на это есть.
- Пункты бэклога `layer-tools-image` и `seed-admin-image` снимает S6, а не S1: на них ссылаются `docs/stack/` и
  `handoff.md`, которые S6 правит по коду тем же коммитом.
- Блок INFRA-HANDOFF о контракте образа — тем же коммитом, что `Dockerfile` (S3), по правилу `infra-impact`; S6
  дополняет этот же блок по коду вызова, второй блок не заводит.
- `layertool` в граф `cmd/api` не входит и `PROJECTS_DIR` не читает: его подключают домены карт (S4 плана
  `onboarding`) — тогда же env, его INFRA-HANDOFF и предел запусков разом (около 40 МБ на запуск, не больше двух).
- Подставная утилита в тестах — сам тестовый бинарь: `TestMain` узнаёт вызов `-I -B <скрипт>` и берёт поведение из
  файла скрипта (окружение задаёт `Check`, через него не передать); выход — `syscall.Exit`, мимо хуков покрытия.
- Пакеты под платформу образа — `pip install --target` с `--platform manylinux_2_28`, `manylinux_2_17` и
  `manylinux2014` своей архитектуры: замок держит колёса x86_64 и aarch64, база — glibc Debian 13. Скрипты пакетов
  (`bin/`) в образ не идут: их shebang ведёт в Python стадии сборки.

## Открытые вопросы
—

## Handoff
- `stit-core-app/infra`: контракт образа — база distroless python3, `/seed-admin`, утилита в `/opt/layer-tools`, код
  читает `PROJECTS_DIR` — блок INFRA-HANDOFF в S6.

## Где мы сейчас
Горизонт: 2–3 часа · масштаб: пачка до трёх шагов (S1–S3).
S1–S6 закрыты, AC1–AC5 подтверждены; находки ревью исправлены или отклонены с причиной. Хвосты — в бэклог,
план закрывается. linux/arm64 не собран.
