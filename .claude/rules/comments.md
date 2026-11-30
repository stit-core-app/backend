---
name: comments
description: Комментарии — только короткие и про WHY. Не засорять код многословной нарративной документацией. Грузится при правке любых .go-файлов.
paths:
  - "**/*.go"
---

# Комментарии

**Default — не писать комментарий.** Хорошее имя функции/типа уже объясняет WHAT. Комментарий допустим, только если без него читатель не догадается о WHY — скрытый инвариант, неочевидное ограничение, workaround под конкретный баг, поведение, которое удивит.

## Запрещено

- **Restate WHAT.** `// returns user by id` над `GetUserByID` — нет.
- **Narration.** Многострочный пересказ "сначала делаем X, потом Y, наконец Z". Код это и так показывает.
- **Архитектурные эссе в package docstring.** Не описывай pattern/принципы рядом с реализацией — это место для `docs/` или `CLAUDE.md`. Особенно касается `package module` файлов.
- **Tombstones.** `// removed XXX`, `// was using Y before` — нет, для этого есть git log.
- **Reference to current task/PR.** `// added for X flow`, `// fix for issue #123` — это в commit message / PR description, не в коде.
- **Flavor commentary.** Художественный пересказ на русском того, что и так видно. "userReaderAdapter — реальный адаптер: проецирует X в Y" — нет.
- **TODO без контекста.** `// TODO: fix this` — бесполезно. Если оставляешь TODO, дай ticket/owner/condition.
- **Section dividers.** `// ===== Helpers =====` — Go-файлы и так структурированы.

## Допустимо (одна короткая строка)

- WHY-инвариант: `// Alias (not new type) so X satisfies Y structurally.`
- Workaround: `// pgx returns []byte for jsonb; cast manually until v5.7 fix.`
- Сюрпризное поведение: `// MUST be called before Start — registers handlers in fx graph.`
- Хитрая константа: `// 90s = upstream nginx idle timeout − 10s safety margin.`

## Чек

Комментарий — одна строка, редко две; длиннее — лишнее: вырази именем/структурой, а «почему так» — в `docs/`/ADR, не в `.go`. После правки глянь diff: добавленный комментарий объясняет невидимое из кода? Нет — удали.

Исключение — комментарии тестов-правил и пакета `internal/archtest`: это текст правила для того, кто получил его отказ (что держит, почему, где выход; перечень правил — комментарий пакета), — абзацем, но без пересказа кода.
