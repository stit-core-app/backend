# Документация

Карта документации репозитория: онбординг, справочники архитектуры и релиза, стык с экосистемой и
артефакты стека.

## Потребителю шаблона
- Онбординг форка — `/init-service`: проектирование стека (`/stack-deep-dive`) → `/de-template` → свои домены (`/scaffold`) → срез доменов идентичности.

## Контрибьютору шаблона
- [contributing.md](contributing.md) — устройство мультиагентной обвязки (`.claude/` и `.agents/`), детерминированные хуки и гейты, выпуск версий обвязки `template/v*`, troubleshooting. **[META]**.

## Reference (переезжает в проект)
- [reference/architecture.md](reference/architecture.md) — раскладка каталогов и слоёв домена, порты и адаптеры, `fx`, контракт ошибок API, outbox и подписчики NATS, граница с `golibinfra`.
- [reference/domain-mapping.md](reference/domain-mapping.md) — маппинг DDD-артефактов из соседней рабочей копии `../strategy` в Go-код и миграции; вход `/scaffold`.
- [reference/release.md](reference/release.md) — выпуск образов, `INFRA HANDOFF` в хаб, версионирование и порядок отката.
- [reference/ecosystem.md](reference/ecosystem.md) — роль сервиса и соседи в корне проекта, маршруты агентов, контракт с хабом `<org>/infra`.

## Design-time источники истины
- **Домены** — в соседней рабочей копии `../strategy` (форк `business-strategy-template`): `docs/projects/<slug>/services/<svc>/domains/`. Проектируются скиллом `/domain-deep-dive` в стратегии; маппинг в Go — [reference/domain-mapping.md](reference/domain-mapping.md).
- [stack/README.md](stack/README.md) — 8 платформенных артефактов стека сервиса (вход `/de-template`).

Операционное ядро агента (`Claude Code, Codex, Antigravity`) — `CLAUDE.md` (`AGENTS.md`). Точка входа сессии — `/smartdev`.
