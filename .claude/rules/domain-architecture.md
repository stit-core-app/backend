---
name: domain-architecture
description: Слои и границы бизнес-доменов internal/domain/. Terse-инварианты; «как и почему» — docs/reference/architecture.md. Грузится при работе с internal/domain/.
paths:
  - "internal/domain/**"
---

# Архитектура домена

Обоснования и примеры — `docs/reference/architecture.md`. Здесь — обязательные инварианты при правке
`internal/domain/` (пометка `archtest` / имя теста / линтер означает машинную проверку в `make check`).

## Инварианты

- **Раскладка по слоям.** `entity.go` (сущности без I/O) · `dto.go` (`<Op>Input/Output`) ·
  `errors.go` (все sentinel `var Err… = errors.New(…)` и типы ошибок с `Unwrap` в sentinel; `fmt.Errorf`
  в корне — только с `%w`; archtest `TestDomainErrorsInErrorsGo`) · `policy.go` (права и чистые
  правила без I/O) · `usecase.go` (оркестрация через порты) · `trusted.go` (междоменный `Trusted` без
  policy + `TrustedErrors`) · `events.go` (payload + неэкспортируемый `subject<Event>`) · `metrics.go`
  (`biz_<domain>_*` под алерт, nil-safe, `outcome.Result`) · `config.go` (`Config` из `*config.App`) ·
  `delivery/{http,nats}/` (ровно один пакет на транспорт, подпакет — только `mocks`) ·
  `infra/postgres/` (единственное место SQL; вне его из `pgkit` доступен лишь `Transactor`) ·
  `infra/<kit>/` · `module/` · `mocks/`. `natskit` — только в `delivery/nats`, `infra` не знает входа
  (`TestDomainPackages`). Пустых файлов нет; мёртвый слой удаляется тем же коммитом.
- **Логика — в usecase и policy, края тонкие.** Вход (`delivery/*`) разбирает запрос, вызывает порт
  своего `*Usecase` (привязанный только через `func(u *<d>.Usecase) <Port> { return u }` в своём
  `module/`) и мапит ответ/ошибку (`<домен>Errors.Map`), не обращаясь к `infra`, драйверам БД,
  `Trusted`, портам корня и китам вне `deliveryKits` (`TestDeliveryReachesUsecaseOnly`,
  `TestDeliveryPortsBoundToUsecase`). SQL держит CRUD, фильтры и атомарные предикаты (`WHERE version = $2`,
  `used_at IS NULL`) без ролевых `CASE`; `module/` — только проводка и перевод типов/ошибок.
- **Право — policy до данных.** Защищённая операция (`authgate.Secured`) вызывает
  `uc.d.Policy.Can…` до обращения к портам; исключение — чтение собственных данных по `caller.UserID`
  из `identity.From(ctx)` (`TestSecuredOperationsAskPolicy`). Для ресурса с владельцем видимость
  передаётся параметром в репозиторий: чужая запись отдаёт `ErrNotFound` (404), а 403 возвращается
  только когда отказ не зависит от существования записи.
- **Вход — проверка поля.** Длины строк считаются в рунах (`utf8.RuneCountInString`), в байтах —
  только лимиты протокола/кита (`254` байта email, `authnkit.MaxPasswordLen` → 422 при регистрации и
  отказ совпадения при входе). Символ NUL отвергается сущностью (422), а в поиске трактуется как
  отсутствие записи (не 500 драйвера). Ключ уникальности нормализуется единым разбором при записи,
  поиске и в антибрутфорсе (`mail.ParseAddress` + `strings.TrimSpace`); входные UUID проверяются
  `idkit.Validate`.
- **Cross-domain — порты и адаптеры.** Прямой импорт другого домена разрешён только корневым пакетом
  из `module/` (и `*_test.go`, `TestLayout`). Потребитель объявляет локальный порт и DTO в своём
  `usecase.go`, а в `module/adapters.go` реализует типовой адаптер поверх `Trusted` поставщика (без
  встраивания чужих типов и без closure между доменами — `TestModulesEmbedNoForeignTypes`,
  `TestModulesOnlyWire`, `TestTrustedOnlyInModules`), исчерпывающе переводя `TrustedErrors`
  (`TestTrustedErrors`). Порт привязывает свой домен, граф доменов ацикличен (`TestDomainDependencies`).
- **Детерминизм и DI (`fx`).** Модуль `fx.Module` с путём пакета в `module/module.go` подключён в
  `cmd/api` (`TestDomainsAreWired`); `fx.As` запрещён (`TestNoFxAs`), хуков `fx.Lifecycle` в `module/`
  нет, `OutboxFor` скоупится через `fx.Private`. Время — только `clockkit.Clock`, UUID и случайность —
  `idkit.NewV7()` и `authnkit` (`TestDomainDeterminism`). Мутабельного состояния в полях `*Usecase` и
  переменных пакета нет.
- **HTTP и контракт ошибок.** Все типы провода в `delivery/http/dto.go` имеют префикс домена и
  конверт `Body.Data` (`json:"data"`, `TestHTTPTypes`). Операции регистрируются только прямым
  `huma.Register` / `sse.Register` под `/api/<ресурс>` с `authgate.Secured` или `httpkit.Public` (и
  записью в `publicOperations`; выдача сессии — `httpkit.IssuesSession`, `TestInputsRegisterInDelivery`).
  Каждая ошибка `errors.go` переводится таблицей `<домен>Errors` и объявляется через `Declare` в
  `openapi.json` (`TestDomainErrorTables`); `Detail` — законченное русское предложение.
- **Транспортная чистота, сессии и логи.** `httpkit`/`natskit`/huma в `usecase` запрещены; личность в
  `ctx` кладёт только `authgate` (`TestIdentityWithOnlyInAuthgate`), именованных возвратов нет
  (`nonamedreturns`). Блокировка, удаление, смена роли и пароля отзывают сессии (`RevokeAll`) в одной
  транзакции с записью `users`, а вход берёт `FOR SHARE`. Логи — только `logkit.Logger` с ключом
  ошибки `error`; в логах и событиях — только ID и факты без секретов, токенов и PII (`TestRootTypes`).
- **Дотошность и гигиена слоя.** Перед коммитом сверь соответствие кода `../strategy`, миграциям,
  `sqlc`, `openapi.json` и `.mockery.yml` (`make gen`), проверь граничные режимы (пустые/битые входы,
  отмена `ctx`, конкурентные транзакции и гонки погашения). Файлы кода > ~400 строк разбивай по
  потокам (`usecase_<flow>.go`, `handler_<op>.go`).

События и джобы — `.claude/rules/events-and-messaging.md`. Миграции и `sqlc` —
`.claude/rules/sqlc-and-migrations.md`. Тесты и мутации — `.claude/rules/tests-pipeline.md`.
