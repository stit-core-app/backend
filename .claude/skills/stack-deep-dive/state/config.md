---
kind: config
ref: docs/stack/config.md
---

## Что копать дальше
- A.3 `/de-template`: сверить `.env.example` с таблицами артефакта. Обязательны все строки Required env, и те, у
  которых нет метки `required` (`AUDIT_RETENTION_DAYS`, `NATS_JETSTREAM_ENABLED`, `OTEL_*`). Их
  `TestEnvExampleHasRequired` не ловит, а boot-тест берёт окружение из `.env.example`.
- `PROJECTS_DIR`, `HOME` и `GIT_*` сервису задаёт compose установки на компьютере, в коде их нет. Строка в таблице
  появится у переменной, которую начнёт читать код.
