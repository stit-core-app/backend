# layer-tools — утилита слоя КПО для образа

Копия утилиты слоя Карты процесса-опыта из шаблона стратегии `business-strategy-template`: `xpm.py` из папки
`xpm-deep-dive`, общая проверка файлов контекста `context.py` из папки `method-context`, их схемы, фикстуры и пример
самопроверки. `Dockerfile` кладёт копию в `/opt/layer-tools` образа `backend`, а пакеты Python по хэшам
`requirements.lock` — в Python образа; пакет `internal/platform/layertool` зовёт `check` подпроцессом на снимке файлов
форка. Правила слоя приходят в сервис только новой копией и новым образом.

Раскладка — как в шаблоне: по ней `xpm.py` находит `context.py` и свои схемы. Файлы копии руками не правят: правку,
ссылку и байткод в копии ловит `sync.sh --check`, его запускают руками — `make check` его не зовёт.

| Файл | Что |
|---|---|
| `manifest.json` | тег и коммит шаблона, sha256 файлов копии, номера форматов и отпечатки схем тегов от `v2.0.0` с теми же номерами |
| `requirements.lock` | пакеты Python из `requirements.txt` утилиты с хэшами колёс PyPI: CPython 3.13, glibc x86_64 и aarch64, чистые колёса |
| `sync.sh` | перенос тега шаблона, замок пакетов, сверка копии |

## Обновить копию

1. `bash layer-tools/sync.sh <клон шаблона> <тег>` — файлы тега, `manifest.json`, учебный форк стека e2e
   `test/fixtures/strategy/` (карта примера клиники с подготовкой и схемы слоя) и эталоны `check --json` и
   `index --json` по нему в `internal/platform/layertool/testdata/`. Утилите нужен Python с PyYAML и jsonschema:
   `python3`, окружение утилиты из шаблона или `PYTHON=<путь>`.
2. Изменился `requirements.txt` утилиты — `bash layer-tools/sync.sh --lock` (сеть: PyPI).
3. `bash layer-tools/sync.sh --check` → OK, дифф копии и эталонов, `make check`, пробная сборка образа.
