---
status: in-progress
parent: —
blocked-by: —
---

# remove-user-handles — снять ручки списка и удаления учётных записей

## Цель
Через API установки нельзя перечислить и удалить учётные записи: пользователь у приложения один, и агент с его входом
через `make api` мог удалить единственную учётную запись. Остаются вход, `getMe`, `getUser` и `updateUser`.

## Контекст
- Операции — `internal/domain/user/delivery/http/handler.go`: `listUsers` (`GET /api/users`) и `deleteUser`
  (`DELETE /api/users/{id}`) снимаются; `updateUser` (`PATCH /api/users/{id}`) остаётся: на нём держится смоук события
  релиза (`test/e2e/test_event_flow.py`, `make e2e-smoke`), других событий из API бэкенд не порождает.
- Кабинет зовёт только `users/me`; команда агента инфры — проекты и карты. Снятые операции не зовёт никто.
- e2e: `test/e2e/test_user_list.py` — весь о списке; `test_authz.py` и `test_user_write.py` — список и удаление.
- `cmd/api/identity_test.go` (`TestSessions`): клиенту отказ в списке и удаление, которое закрывает сессии, — через
  HTTP; закрытие сессий при удалении держит тест usecase `Delete`.
- Снятие операций — breaking API: блок INFRA-HANDOFF в `.claude/plans/handoff.md` (rule `infra-impact`).

## Не входит
- Usecase, policy и хранилище списка и удаления (`List`, `Delete`, `CanList`, `CanDelete`): их держат тесты и правила
  домена как образцы — пункт `user-list-delete-usecase` бэклога.
- `PATCH /api/users/{id}` и смена статуса через него — риск блокировки единственной учётной записи: пункт
  `user-self-block` бэклога.

## Критерии приёмки
- [x] **AC1** — В контракте нет `listUsers` и `deleteUser`, `updateUser` на месте. Проверка: `grep -c` по
  `openapi.json` → `listUsers` 0, `deleteUser` 0, `updateUser` 1
  - Подтверждено: `grep -c '"operationId": "listUsers"' openapi.json` → 0, `deleteUser` → 0, `updateUser` → 1
- [x] **AC2** — Гейт зелёный, якоря мутаций — по одному месту в дереве. Проверка: `make check` → `✓ check clean`;
  `make mutate A=--anchors` → OK
  - Подтверждено: `make check` → `✓ check clean`; `make mutate A=--anchors` → `OK: якоря … — по одному месту в дереве`
- [x] **AC3** — e2e не зовёт снятые операции, смоук прав проверяет, что их нет. Проверка: `grep -rn` по `test/` → нет
  ожиданий 200 и 204 от `GET /api/users` и `DELETE /api/users/{id}`
  - Подтверждено: `test_user_list.py` снят; `test_authz.py` ждёт 404 или 405 от `GET /api/users` и
    `DELETE /api/users/{id}` у клиента и у admin; `test_delete_user` снят

## Шаги
- [x] **S1** — 40 мин: ручки списка и удаления сняты, PATCH на месте
  - Проверка: `make check` → зелёный · Закрывает: AC1, AC2, AC3
  - Сделано: операции, DTO и таблицы ошибок `listUsers` и `deleteUser` сняты, тесты хендлера, `TestSessions` и e2e —
    под это; блоки мутаций M22 и M22b — на `updateUser`, блоки списка сняты; INFRA-HANDOFF; бэклог; `make check` →
    `✓ check clean`; Review: гейт
- [ ] **S2** — 5 мин: план закрыт
  - Проверка: `make plan-check` → OK · Зависит от: S1

## Решения
- `updateUser` остаётся — на нём смоук события релиза; список и удаление сняты.
- Usecase `List` и `Delete` без ручек остаются до решения о правилах-образцах домена: снять их — правка правил и
  примеров скиллов, отдельная работа.

## Handoff
- Хаб: блок INFRA-HANDOFF о снятых операциях — в `.claude/plans/handoff.md`, уходит с релизом.

## Где мы сейчас
Горизонт: S1–S2 · масштаб: шаг — коммит на зелёном `make check`.
S1 сделан. Дальше — S2: план удаляется отдельным коммитом.
