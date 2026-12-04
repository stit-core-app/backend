---
trigger: always_on
description: "Карта узких правил и скиллов stit-core-app/backend для агентов, читающих AGENTS.md и .agents/."
---

# Узкие правила репозитория backend (`.claude/rules/`)

Перед правкой соответствующей области читай правило из `.claude/rules/`:

| Правило | Когда читать |
|---|---|
| `forward-only.md` | любая правка документации, правил, планов или комментариев |
| `domain-architecture.md` | бизнес-домены в `internal/domain/` и границы слоёв |
| `sqlc-and-migrations.md` | миграции в `migrations/`, SQL-запросы и генерация `sqlc` |
| `events-and-messaging.md` | события, outbox и NATS |
| `tests-pipeline.md` | юнит-, интеграционные, e2e-тесты и мутации |
| `infra-impact.md` | правки, влияющие на `infra` (env, порты, миграции, релиз) |
| `comments.md` | комментарии в `**/*.go` (только WHY) |
| `env-local.md` | локальные `.env*` и секреты |

Скиллы репо подключены в `.agents/skills/` (симлинки на `.claude/skills/`).
