---
name: tests-pipeline
description: Инварианты тестов, моков, фикстур, покрытия, мутаций и проверки живого рантайма. Грузится при работе с тестами или testkit. Процедура скаффолда — skill scaffold; e2e-харнес — test/README.md.
paths:
  - "**/*_test.go"
  - "internal/testkit/**"
  - ".mockery.yml"
---

# Тесты

Процедура добавления моков и доменных тестов — skill `scaffold`; pytest e2e-харнес — `test/README.md`.
Здесь — обязательные инварианты тестового контура.

## Дотошность: поведение, живой рантайм и граничные режимы

- Утверждай точный результат, ошибку (`require.ErrorIs`) и побочные эффекты: вызовы портов с точными
  аргументами, состояние в БД, запись в outbox (`outboxtest.Recorder`), исход метрики
  (`metrictest.NewProvider` + `require.InDelta`). Пустых тестов без ассертов не держим
  (`TestTestsAssert`).
- Не ограничивайся happy path и формальными моками — проверяй реальный рантайм и граничные условия:
  холодный старт и чистую остановку графа (`TestBoot`), пустые и невалидные входы (NUL, границы длины,
  битый UUID, чужой `Origin`), отмену и дедлайн `ctx`, повторную доставку событий, тики фоновых задач
  на `clockkit` и конкурентные транзакции (гонки `version`, одноразовое погашение, отзыв сессий).
- Следи за чистотой логов и ресурсов: прогон не должен порождать неожиданных `WARN`/`ERROR` или
  подвисших горутин, а все временные файлы, контейнеры и пробные `git worktree` обязаны убираться за
  собой (в том числе при падении). Красный тест под багованый код не подгоняют — сначала раскрути
  первопричину (`skill triage-failure`, петля `RED → GREEN` одним коммитом).

## Структура и стиль

- `<file>_test.go` рядом с `<file>.go`; пакет `<pkg>_test` (white-box `<pkg>` — только для закрытых
  хелперов и таблиц ошибок). Сообщения отказов в тестах — на английском.
- Ассерты — строго `require` (`stretchr/testify/require`) + `handlertest.Assert*` (без `assert` и
  ручных `t.Fatalf`). Однотипные наборы данных — table-driven slice структур с `t.Run(tc.name)`;
  разный arrange — отдельные `Test<Method>_<Scenario>`.
- `t.Parallel()` обязателен в каждом юнит-тесте и его сабтестах; в интеграционных тестах — на верхнем
  уровне (у каждого теста своя БД, а сабтесты внутри него идут последовательно). Fuzz-цели — без
  `t.Parallel()`.
- Время — фиксированный `clockkit.NewFixed(time.Date(…))`, без `time.Now()` и `time.Sleep`. Горутина
  внутри теста не вызывает `require` (`testifylint`), а передаёт ошибку в основной поток через канал.

## Минимум покрытия по слоям

| Слой | Обязательные тесты |
|---|---|
| `policy.go`, `entity.go` | table-driven юнит-тесты; для строковых парсеров/нормализации — `+fuzz` (`entity_fuzz_test.go`) |
| `usecase.go`, `trusted.go` | юнит-тесты через строгие моки портов и настоящую `NewPolicy()` (`newUC(t, …)`); для `Trusted` — сверка всех строк `TrustedErrors` (`TestTrustedErrors`) |
| `delivery/http` | `handlertest` (с `authgate.CookieScheme(identitytest.Extract)` для защищённых ручек) + white-box `errors_test.go` на полноту `Declare` (`TestDomainErrorTables`) |
| `delivery/nats` | юнит-тест обработчика (включая redelivery) + `contract_test.go` с реальным событием поставщика (`TestSubscriptionsHaveContractTest`) |
| `module/adapters.go`, `infra/<kit>/` | юнит-тест адаптера поверх `Trusted` (поля, передача `ctx` транзакции и все ошибки `TrustedErrors` → sentinel потребителя); тест адаптера кита на реальном ките или фейке `testkit` |
| `infra/postgres/repository.go` | `//go:build integration` на `testkit.StartPostgres`: чтение/запись, фильтры, `version`, битый UUID → not-found, отменённый `ctx` → обёрнутая ошибка драйвера |
| `cmd/api`, `cmd/migrate`, `cmd/seed-admin` | `fx.ValidateApp`, `TestFxGraphHasNoContext`, `TestHTTPOperations` (`publicOperations` и `openapi.json`), `healthcheck_test.go`, `TestMainLogsStartFailure`, интеграционный `TestBoot`, лесенка `cmd/migrate` и потоки `identity_test.go` |

Сквозной e2e-харнес (`test/`, `make e2e` и релизный `make e2e-smoke`) сначала гонит `ruff check` и
`mypy`, затем поднимает Docker-стек и проверяет потоки между доменами.

## Моки, фикстуры и интеграционный контур

- Моки генерирует `mockery` v3 по `.mockery.yml` (`make gen`, контроль дрейфа — `make gen-check`);
  пакеты `mocks` импортируются только из `*_test.go`. Порт `Authorizer` не мокается (берётся реальная
  `Policy`), а для протокольного или чистого детерминированного порта с рукописным фейком запись из
  `.mockery.yml` убирается (мок и фейк одновременно не живут).
- Ожидания побочных эффектов в `newUC` задаются с точными аргументами и явной кратностью (`.Once()`,
  `.Times(n)`, без `.Maybe()` — `TestTestsAssert`); участие в транзакции проверяется
  `mock.MatchedBy(pgkit.InTx)`, контекст вызывающего — через `internal/testkit/identitytest`.
- Единственный допустимый build-tag в репо — `//go:build integration` у `*_test.go`, без суффиксов ОС
  и архитектуры (`TestBuildConstraints`). Вне `-short` отсутствие Docker роняет тест, а не скипает
  его; в `internal/archtest` любые `t.Skip*` запрещены `TestMain`.

## Coverage

`make cover-check` (шаг `make check`) проверяет профиль совмещённого прогона `make test-int` по
`internal/`, `pkg/` и `cmd/` (сгенерированный код sqlc/mockery и `internal/testkit/` исключены):
порог — **100%** statement'ов `internal/` и `pkg/`, а также отсутствие непокрытых функций в `cmd/`
кроме `main` (`TestMainOnlyEnters`, `init()` в коде запрещён `gochecknoinits`). Неисполнимые по
построению ветки перечисляются в `scripts/tools/cover.sh` только как осознанное ослабление гейта
(`CLAUDE.md` § Сначала спросить).

## Мутации

Силу ассертов сверх покрытия проверяет `make mutate` (`scripts/tools/mutate.py`, спецификация
текстовых замен «было → стало» — `scripts/tools/mutants.txt` без номеров строк):
- раннер исполняет мутации параллельно в изолированных worktree `.cache/mutate/wt*` по снимку
  рабочего дерева (не трогая файлы разработчика) на общих контейнерах `TESTKIT_SHARED` и гарантированно
  убирает контейнеры прогона (`mutate.run`) по завершении и при обрыве;
- быстрые проверки спецификации без Docker: `make mutate A=--anchors` (якоря и файлы кода без единой
  мутации), `make mutate A=--build` (компиляция всех мутаций), `make mutate A=--check` (оба шага);
  точечный прогон — `make mutate A="<id> …"`;
- результаты кешируются по ключу блока и затронутых файлов; перед релизом обязателен строгий прогон
  `make mutate A=--strict` (перепроверяет текущий снимок с нуля и падает на выживших мутациях,
  таймаутах, устаревших якорях, несобравшихся заменах, убитых эквивалентах `=` и файлах без мутаций;
  `A=--fresh` сбрасывает весь кеш);
- любая новая логика (ветвление, правило, маппинг ошибок, SQL-запрос) пополняет `mutants.txt` блоками
  `<домен>-<код>` **тем же коммитом** с подтверждением их убийства; пометка эквивалентной мутации `=`
  или удаление блока — ослабление проверки (`CLAUDE.md` § Сначала спросить).
