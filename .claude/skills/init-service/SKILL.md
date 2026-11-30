---
name: init-service
description: Оркестратор онбординга форка go-backend-template — ведёт планом с этапами путь форк → проектирование стека (stack-deep-dive) → de-template → свои домены из соседнего `<org>/strategy` (без него — по описанию юзера) → домены идентичности (остаются или prune по `docs/stack/auth.md`), пока проект не перестанет помнить про шаблон. Используй на свежем форке (module path ещё go-backend-template) или когда юзер хочет развернуть свой сервис из шаблона. Сам не проектирует и не де-темплейтит — чейнит специализированные скиллы по порядку.
---

# Skill: init-service (онбординг-оркестратор)

Дирижёр пути «форк шаблона → свой проект». Не проектирует и не генерирует сам — **ведёт по этапам и
чейнит** специализированные скиллы: docs первичны, код разворачивается по ним. Этапы идут один раз и
по порядку, каждый — вход следующего; цикла нет.

## Когда применять

- Юзер (или фоновый агент из корня проекта) запускает онбординг форка: «развернул форк, что дальше»
- Свежий форк: module path ещё `…/go-backend-template`

## Когда НЕ применять

- Проект уже де-темплейтизирован (свой module path) и плана онбординга нет — это обычный день-в-день,
  `/smartdev`.
- Домен или ручка в уже свой проект — не онбординг: маршрут по таблице «Маршрут задачи» (CLAUDE.md).

## План онбординга

Онбординг — несколько сессий и коммитов, поэтому он идёт планом `onboarding` в `.claude/plans/` (skill
`/plan`): шаги — этапы ниже с их гейтами, точка возобновления — «Где мы сейчас» (`/smartdev` после
`/clear` поднимет его сам). Есть план — продолжай с его «Где мы сейчас»; нет — заведи, этап 0 первым
шагом.

## Этапы

Гейт этапа — по коду выхода самого `make check`:
`mkdir -p .cache && make check > .cache/check.log 2>&1; echo rc=$?` — на свежем форке `.cache/` ещё нет, а
`make check | tail` отдаёт код `tail` и прячет красный гейт; коммит этапа — только при `rc=0`.

### 0. Pre-flight

- Не канонический шаблон: `git config --get remote.origin.url` — не `stit-core/go-backend-template` (иначе СТОП:
  онбординг разрушит шаблон; гейт держит то же — archtest `TestCanonicalTemplate`).
- `make setup` прогнан (pinned dev-tools + git-хуки), `make check` зелёный.
- Планы шаблона — не форка: до плана `onboarding` убери их (de-template A.4), иначе `/smartdev`
  предложит продолжить работу шаблона.
- Форк со слитой историей (репо сервиса заведено раньше — с README, история шаблона влита
  `git merge --allow-unrelated-histories`): remote шаблона — сразу, с веткой и тегами, push в него закрыт;
  заведённый раньше remote команда оставляет:
  ```bash
  git remote get-url template >/dev/null 2>&1 ||
      git remote add --no-tags template git@git.stit.tech:stit-core/go-backend-template.git
  git remote set-url --push template no_push
  git fetch --no-tags template main 'refs/tags/template/*:refs/tags/template/*'
  ```
  Ветка `template/main` — для первой отправки в непустой origin: pre-push судит сообщения коммитов, которых нет в
  ветках remote'ов, а историю под тегами `template/*` засчитывает только при push в пустой remote. Теги — образцы
  доменов идентичности после prune (CLAUDE.md § Проектирование первично) и база переноса обвязки (`/upgrade`).
  Форк, созданный из шаблона, несёт его историю и теги сам.
- Strategy-репо: `../strategy` (форк `business-strategy-template`) — откуда домены сервиса
  (`docs/projects/<slug>/services/<svc>/domains/`, нужные — `stable`). Нет его — режим без strategy:
  домены этапа 3 — по описанию юзера, в «Решения» плана — строка об этом.

### 1. Стек → `stack-deep-dive`

- **Чейнь в `stack-deep-dive`**: 8 артефактов `docs/stack/` волнами фундамент → роллап до `status:
  stable` с непустой `Generates` в каждом — вход `de-template`. В `service.md § Identity` —
  `project-slug`, `service-slug`, `strategy-path` (без strategy — `—`); в `auth.md` — `identity`: `own`
  (учётные записи в этом сервисе) или `external` (токены выпускает другой сервис или IdP).
- Gate: `make validate-stack-docs A=--stable` зелёный, state `stack-deep-dive` чист по
  `**blocker**`-вопросам.

### 2. Платформа → `de-template`

- **Чейнь в `de-template`**: module path, README, `.env.example`, планы с чистого листа, wiring
  `internal/platform/*` и `cmd/api` по секциям `Generates`. Домены он не трогает: скоуп `SECURITY.md` с путями своих
  доменов — на этапе 3, когда они есть.
- Gate: `make check` зелёный.

### 3. Свои домены — по таблице «Маршрут задачи»

Каждый домен сервиса — в Go-код по таблице «Маршрут задачи» (CLAUDE.md): `scaffold` (вариант domain)
читает stable-артефакт `<strategy-path>/docs/projects/<slug>/services/<svc>/domains/<ctx>/` (маппинг
секций → код — `docs/reference/domain-mapping.md`); без strategy — контракт домена (сущность, операции,
права, события) от юзера одним блоком, юзер подтверждает. Домены на месте — скоуп `SECURITY.md`: их права
(`policy.go`) и данные, которые они держат (путь, которого ещё нет, `TestProseReferencesExist` не пускает). Gate:
свой домен подключён, `make check` зелёный.

### 4. Домены идентичности

Решение — `identity` в `docs/stack/auth.md`:
- `own` — `auth`, `user`, `verification` остаются доменами проекта и растут по его артефактам, как свои;
- `external` — prune по `references/prune.md`: пути `.template/identity` и подключение их в `cmd/`.
  Только после этапа 3 — без своих доменов сервису нечего регистрировать. С `events: none` в
  `docs/stack/messaging.md` тот же коммит снимает и платформу событий — чек-лист «Сервис без событий»
  (`.claude/skills/de-template/references/wiring.md`): гейт судит решение после prune.

Gate: `make check` зелёный.

### 5. Финал

Канал обвязки — remote шаблона без его тегов, push в него закрыт: иначе случайный push проекта уйдёт в шаблон,
а через его зеркало — на GitHub. О новом теге `template/vX.Y.Z` скажет `make doctor` (`git ls-remote`, сеть — не
ошибка), перенос — `/upgrade`. Remote, заведённый раньше (при клоне форка или на этапе 0), команда оставляет и
закрывает в него push:

```bash
git remote get-url template >/dev/null 2>&1 ||
    git remote add --no-tags template git@git.stit.tech:stit-core/go-backend-template.git
git remote set-url --push template no_push
```

Gate: `make doctor` → строка `template:` с версией обвязки форка, без «remote template не заведён»;
`git remote get-url --push template` → `no_push`.

Проект больше не помнит про шаблон: сообщи юзеру — онбординг закрыт, план удалён (skill `/plan`),
дальше — `/smartdev`; релиз образов — `/release`; обновления golibinfra и обвязки шаблона
(`.template/`) — `/upgrade`.

## Что init-service НЕ делает

- Не интервьюирует по доменам сам — это `/domain-deep-dive` в соседнем strategy-репо; по стеку —
  `stack-deep-dive`.
- Не лезет в `state/` чейненных скиллов — только проверяет чистоту `**blocker**`-вопросов как гейт.
- Не правит фундамент руками и не де-темплейтит — это `de-template` по stable `docs/stack`.
- Не меняет порядок этапов: de-template до стабильного стека, prune до своих доменов.
