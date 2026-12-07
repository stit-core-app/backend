# Architecture

Справочник архитектуры сервиса: каталоги, слои бизнес-домена, порты и адаптеры, жизненный цикл `fx`,
контракт ошибок API, outbox и граница с `golibinfra`. Контекстные правила (`.claude/rules/*.md`)
держат краткие инварианты для правок и ссылаются сюда за обоснованием.

## Каталоги

| Каталог | Назначение | Разрешённые импорты |
|---|---|---|
| `internal/domain/<d>/` | изолированный бизнес-домен (слои ниже) | `internal/platform`, `pkg`, киты; чужой домен — только из `module/` |
| `internal/domain/<d>/infra/<kit>/` | адаптер порта домена к киту, внешнему каналу или сгенерированному клиенту из `pkg/` | корень своего домена, кит, клиент |
| `internal/platform/` | общий клей сервиса: конфиг и prod-гард (`config`), сессия (`authgate`), лимит `/api/auth/*` (`authlimit`), личность (`identity`), outbox (`events`), утилита слоя из образа (`layertool`) | `pkg`, киты; доменов не знает |
| `pkg/` | чистые правила и типы сервиса без I/O (`policy`, `paging`, `outcome`) и сгенерированные клиенты (`make gen`, `TestGeneratedHeaderOnlyInGeneratorOutput`) | `pkg`, киты |
| `cmd/` | точки входа: `api`, `migrate`, `seed-admin` | любые пакеты модуля |
| `internal/testkit/`, `internal/archtest/` | тестовые фикстуры и машинные проверки архитектуры и обвязки | — |

Других каталогов в `internal/` нет; каждый пакет и подпакет в `pkg/` обязан быть перечислен в
`pkgPackages` (`internal/archtest/layout_settings_test.go`, `TestLayout`). Переиспользуемый вне
одного сервиса примитив выносится в `golibinfra` (§ Граница с golibinfra).

## Слои домена

Каждый домен `internal/domain/<name>/` — изолированный bounded context:

```text
<domain>/
├── entity.go        доменные сущности и value-объекты без инфраструктуры и I/O
├── dto.go           входные и выходные структуры usecase (без тегов транспорта)
├── errors.go        sentinel-ошибки var Err… и доменные типы ошибок с Unwrap
├── events.go        payload-структуры outbox-событий и неэкспортируемые subject-константы
├── policy.go        авторизация и чистые бизнес-правила без I/O
├── usecase.go       оркестрация бизнес-логики через интерфейсы-порты
├── trusted.go       междоменные операции без проверки policy (Trusted и карта TrustedErrors)
├── metrics.go       бизнес-метрики для алертов (biz_<domain>_*_total), nil-safe методы Record*
├── config.go        типизированный Config домена (собирается в module/ из *config.App)
├── delivery/http/   операции huma/v2 + chi: handler.go, dto.go, view.go
├── delivery/nats/   подписчики NATS JetStream: handler.go, dto.go, contract_test.go
├── infra/postgres/  repository.go, queries/*.sql и сгенерированный пакет db/ (sqlc)
├── infra/<kit>/     адаптеры портов к китам и внешним каналам (infra/outbox, infra/logmail)
└── module/          проводка fx (module.go) и междоменные адаптеры (adapters.go)
```

### Обязательность файлов

Пустых файлов-заглушек не держим — файл создаётся только вместе с реальным содержимым, а потерявший
потребителей слой удаляется тем же коммитом:

| Файл | Условие существования |
|---|---|
| `entity.go`, `errors.go`, `usecase.go`, `module/module.go` | обязательны в каждом домене |
| `dto.go` | есть хотя бы один `Input`/`Output`-тип (метод с 1–2 скалярами обходится без DTO) |
| `policy.go` | есть проверка прав вызывающего или чистые правила валидации домена |
| `events.go` | домен публикует события в outbox (в паре с `infra/outbox/outbox.go`) |
| `metrics.go` | есть сигнал, на который ставится алерт (без счётчиков «на всякий случай») |
| `config.go` | у домена есть параметр из окружения (собирается в `module/` из `*config.App`) |
| `trusted.go` | другой домен вызывает данные или действия этого домена через порт |
| `delivery/http/view.go` | есть HTTP-ответ с телом (маппинг сущности в представление) |
| `delivery/nats/` | домен подписан хотя бы на один subject JetStream |
| `module/adapters.go` | домен адаптирует `Trusted` другого домена под свой порт |

### Что запрещено класть в каждый слой

| Слой | Запрещено |
|---|---|
| `entity.go` | любой I/O и импорт `infra/`, `delivery/` или китов (допустимы stdlib, `internal/platform/identity`, `pkg/policy`) |
| `policy.go` | I/O и инфраструктура; возвращает только чистые решения (`pkg/policy.Decision` или `bool`) |
| `dto.go`, `events.go` | теги транспорта (`json`, huma) и методы с I/O (`TestRootTypes`); в `events.go` — также поля с секретами и PII |
| `errors.go` | функции-конструкторы, неэкспортируемые переменные и посторонняя логика (`TestDomainErrorsInErrorsGo`) |
| `usecase.go` | пакеты транспорта (`httpkit`, `natskit`, huma, `net/http`), создание новых ошибок мимо `errors.go`, `fmt.Errorf` без `%w`, изменяемое состояние между запросами (`TestDomainDeterminism`) |
| `delivery/*` | бизнес-ветвления, импорт чужих доменов, своего `infra/`, драйверов БД, портов/зависимостей корня и китов вне списка `deliveryKits` (`TestDeliveryReachesUsecaseOnly`) |
| `infra/postgres` | ролевые `CASE`-ветвления и бизнес-политики в SQL (запросы выполняют CRUD, фильтры и атомарные предикаты) |
| `module/` | бизнес-логика, хуки `fx.Lifecycle` и прямые обёртки китов или клиентов (`TestModulesOnlyWire`) |

### Канон именования

- **Domain-DTO** (`dto.go`): `<Op>Input` / `<Op>Output` (передаются в usecase по значению), страницы
  списков — `paging.Page` (`pkg/paging`).
- **События** (`events.go`): `<Aggregate><PastEvent>` без json-тегов, время — `At time.Time`,
  subject — неэкспортируемая константа `subject<Event>` без суффикса `.v1` у первой версии
  (`TestSubjectVersions`); ломающая смена схемы — новый subject `.v2`.
- **Sentinel-ошибки** (`errors.go`): `Err<What> = errors.New("<domain>: <lowercase text>")`.
- **HTTP-DTO и операции** (`delivery/http/dto.go`): глобально уникальные имена с префиксом домена
  (`<Domain><Op>Input/Output`), тело ответа в конверте `Body.Data` (`json:"data"`, у списков —
  `data` + `total`, `TestHTTPTypes`), `OperationID` в lowerCamel (`loginUser`, `getUser`).
- **Метрики** (`metrics.go`): `biz_<domain>_<event>_total` через `bizmetric`, метка исхода — строго
  типизированный `outcome.Result` (`pkg/outcome`), все `Record*` безопасны на `nil`-приёмнике.
- **Репозиторий**: запись новой строки — `Insert<Entity>` (в методе репозитория и аннотации `sqlc`).

### Разбиение переростков

Рукописный файл кода (кроме `*_test.go`) длиннее ~400 строк разбивается по потокам внутри пакета
(`usecase_<flow>.go`, `handler_<op>.go`); интерфейсы портов, `UsecaseDeps`, `Usecase` и `NewUsecase`
остаются в `usecase.go`.

### Usecase-канон

- **Зависимости и порты:** интерфейсы портов объявляются вверху `usecase.go`; `UsecaseDeps` с `fx.In`
  завершается хвостом `Audit?, Log, Clock, Metrics` и хранится в `Usecase` целиком (`uc.d.Repo`);
  именованные возвраты запрещены (`nonamedreturns`). Время — только `clockkit.Clock`, новые UUID —
  `idkit.NewV7()`, IP клиента — `identity.IPFrom(ctx)`.
- **Авторизация до данных:** метод за защищённой операцией (без `httpkit.Public`) вызывает
  `uc.d.Policy.Can…` до чтения и записи в порты. Единственное исключение — чтение собственных данных
  по `caller.UserID` из `identity.From(ctx)` (`Me`, `ChangePassword` или выборка своих записей перед
  проверкой квоты в `policy`), что контролирует `TestSecuredOperationsAskPolicy`.
- **Видимость ресурса с владельцем:** `policy.CanSeeAll(ctx, caller)` вызывается до запроса в БД, а
  фильтр владельца передаётся параметром репозитория (`owner := caller.UserID`, при праве видеть всё
  — `""`): чужая запись возвращается как `ErrNotFound` (404), не раскрывая факт её существования.
- **Метрики и аудит:** метод с метрикой записывает исход ровно один раз в публичной обёртке над
  внутренним методом. Чувствительные операции (вход, выход, повтор refresh, смена/сброс пароля,
  верификация, `seed-admin`) пишут аудит через хелпер домена только с ID учётной записи (без email и
  секретов); перебор неизвестных адресов остаётся в метриках и access-логе edge-прокси.
- **Конкурентность сессий и паролей:** блокировка, удаление, смена роли или пароля обновляют `users`
  и в той же транзакции отзывают все сессии (`RevokeAll`), а вход открывает сессию под `FOR SHARE`
  строки пользователя (`Trusted.LockByID`); сброс пароля дополнительно сверяет версию учётной записи.
  Хэшер `authnkit.Hasher` ограничен очередью: при перегрузке (`authnkit.ErrBusy`) все пути пароля
  единообразно отдают доменный `ErrBusy` → 503 `<DOMAIN>_BUSY` с `Retry-After`, а вход и смена пароля
  возвращают квоту антибрутфорса через `LoginGuard.Refund` на неотменяемом контексте.
- **Ротация refresh-токена:** повтор погашенного токена в пределах `SESSION_RETRY_WINDOW`, пока новый
  токен ещё не использован, трактуется как потерянный по сети ответ и выдаёт свежий токен без
  закрытия сессии; повтор за пределами окна (`*session.ReusedError`) отзывает всю сессию и пишет
  аудит `refresh_reused`.

## Ports & adapters (cross-domain)

Прямой импорт между бизнес-доменами запрещён `TestLayout` (`archkit`). Если домену A нужны данные или
действие домена B, A объявляет локальный порт и свои DTO в `A/usecase.go`, а пакет `A/module/`
реализует адаптер в `adapters.go` поверх `B.Trusted`:

- **Поставщик (`trusted.go`):** экспортирует `Trusted` (операции без `policy`, так как право уже
  проверил вызывающий домен) и карту `TrustedErrors` («метод → список sentinel-ошибок»). `Trusted`
  разрешено вызывать только из `module/` других доменов (`TestTrustedOnlyInModules`), а полноту
  `TrustedErrors` держат `TestTrustedErrors` и reflect-тест поставщика.
- **Адаптер (`module/adapters.go`):** отдельный тип и конструктор на домен-поставщика, без
  встраивания чужих структур (`TestModulesEmbedNoForeignTypes`), без identity-closure между доменами
  и без ветвлений по сырым полям сущности поставщика (вычисляемые свойства даёт метод самой сущности,
  например `CanLogin()`). Каждая ошибка вызываемого метода из `TrustedErrors` исчерпывающе мапится в
  sentinel домена-потребителя.
- **Привязка и ацикличность:** порт домена привязывает только его собственный `module/` или `infra/`,
  а граф зависимостей доменов по `module/` обязан быть ацикличным (`TestDomainDependencies`);
  встречную реакцию развязывают событием через outbox.

## fx

Граф сервиса собран в `service` (`cmd/api/main.go`) и проверяется статически (`TestFxGraphValidates`)
и вживую на контейнерах (`TestBoot`):

- **Модули и привязки:** один `fx.Module` на пакет с именем-путём от корня репо. Провайдеры
  возвращают интерфейс порта напрямую; если тип реализует несколько портов или принадлежит киту,
  используется локальный identity-closure. `fx.As` запрещён (`TestNoFxAs`), `fx.Annotate` — только
  для `name:` и `group:`. Порт пакета `delivery/*` привязывается исключительно к `*Usecase` своего
  домена (`TestDeliveryPortsBoundToUsecase`).
- **Конфигурация и prod-гард:** киты читают окружение своими `<kit>.NewConfig`, настройки сервиса —
  `config.App`. Вне `APP_ENV=dev` `config.Guard` (`config.ProvideUnsafe`) блокирует старт с
  небезопасными флагами (`COOKIE_SECURE=false`, `LOG_REDACT_DISABLED=true`, `HTTP_DOCS_ENABLED=true`,
  пустой `JWT_AUDIENCE`, демонстрационный `JWT_SECRET` или dev-заглушка `logmail`). `context.Context`
  в корень графа не провайдится (`TestFxGraphHasNoContext`).
- **Порядок старта и бюджет остановки:** `httpkit.Module` стоит на верхнем уровне `fx.New`, поэтому
  начинает слушать после `OnStart` всех модулей и останавливается первым. Общий `stopTimeout` (30s)
  делится между HTTP (`HTTP_SHUTDOWN_DRAIN_DELAY` + `HTTP_SHUTDOWN_TIMEOUT` ≤ 20s) и последующим
  дренажем подписок NATS, пула БД и телеметрии (`NATS_DRAIN_TIMEOUT` ≤ 10s); несовместимые таймауты
  отклоняет на старте `checkStopBudget`.
- **Логирование старта и чистота графа:** события `fx` идут через `logkit.FxLogger` с перехватом
  паник (`fx.RecoverFromPanics`, `TestMainLogsStartFailure`). Киты без реального потребителя в граф
  не включаются, чтобы сервис не требовал лишних подключений и миграций.

## HTTP DTO naming (huma)

`huma` регистрирует схемы всех доменов в едином реестре OpenAPI по имени Go-типа, поэтому все типы
провода в `delivery/http/dto.go` несут префикс своего домена (`UserListOutput`, а не `ListOutput`;
проверяет `TestHTTPTypes`).

Операции регистрируются только прямым вызовом `huma.Register` (или `sse.Register`) внутри
`delivery/http` домена без коротких обёрток `huma.Get` и декораторов (`TestInputsRegisterInDelivery`),
а сводит их `registerHTTP` в `cmd/api/http.go` (там же `Cache-Control: no-store` для `/api/*` и
`authlimit.Middleware` для `/api/auth/*`). Каждая операция либо защищена `authgate.Secured(op)`,
либо явно открыта `httpkit.Public(op)` и внесена в `publicOperations` (`cmd/api/api_test.go`).
Операция выдачи сессии (`loginUser`) дополнительно помечается `httpkit.IssuesSession(op)`.

## Контракт ошибок API

Все ошибки HTTP отдаются в формате `httpkit.APIError` (RFC 9457 `application/problem+json`) с
машинным `code` (`<DOMAIN>_<WHAT>`), русским предложением `detail`, корреляцией `request_id` и
массивом `errors[]` для ошибок полей (422). Причины 5xx клиенту не раскрываются и остаются в логе.

- Каждая ошибка из `errors.go` домена имеет ровно одно правило в `delivery/http`, собранное в
  `<домен>Errors` (`httpkit.ErrorMap`). Хендлер возвращает ошибкой только `nil` или
  `<домен>Errors.Map(err)`, а при регистрации операции вызывает `Declare` своей таблицы ошибок для
  генерации точных кодов в `openapi.json` (`TestDomainErrorTables`). Операции под `/api/auth/*`
  включают также `authlimit.Rule` (429 `RATE_LIMITED`).
- Ответы инфраструктурного слоя `httpkit` добавляет в OpenAPI сам (общий 429 с `Retry-After`, 503
  `REQUEST_TIMEOUT`, 413 `BODY_TOO_LARGE`, 401 с `WWW-Authenticate`, 503 на `/ready`).
- Защита от межсайтовой подделки на соседних поддоменах: любой изменяющий запрос с cookie сессии без
  разрешённого `Origin` из `HTTP_CORS_ORIGINS`, а также запрос к `httpkit.IssuesSession` с чужим
  `Origin` (или без `Origin` и не в `application/json`) отвергается кодом 403 `ORIGIN_NOT_ALLOWED`
  до чтения тела и вызова хендлера.

## События и messaging

HTTP, дренаж outbox, подписчики NATS и фоновые задачи работают в едином процессе `cmd/api`:

- **Transactional outbox на домен:** событие записывается в `outbox_<domain>` в одной транзакции БД с
  изменением агрегата (`pgkit.Transactor.WithTx` → `outboxkit.Publisher.Publish`). Модуль домена
  подключает `events.OutboxFor` приватно (`fx.Private`), а дренаж публикует записи в NATS JetStream с
  `Nats-Msg-Id` для дедупликации; после `OUTBOX_MAX_ATTEMPTS` отравленная запись помечается `dead`.
- **Подписчики (`delivery/nats/`):** durable-консьюмеры JetStream (`natskit.SubscribeOnStart` +
  `SubscribeStreamJSON`) объявляют собственный локальный DTO и обязательно покрываются контрактным
  тестом `delivery/nats/contract_test.go`, проверяющим доставку реального JSON-события из usecase
  домена-поставщика (`TestSubscriptionsHaveContractTest`).
- **Идемпотентность схемы (at-least-once):** повторная доставка гарантированно безопасна за счёт
  уникальных ключей и раздельного учёта записи и внешнего эффекта (колонка `sent_at` обновляется
  после отправки письма/вебхука, погашенная запись повторно эффект не открывает — образец в
  `verification`).
- **Фоновые задачи и kit-таблицы:** периодические задачи домена регистрируются через
  `timerkit.ProvideJob` и вызывают метод usecase; таблицы китов (`audit_log`, `bruteforce_attempts`,
  `authn_sessions`, `outbox_<domain>`) мигрируются и очищаются самими китами (источники перечисляются
  в `cmd/migrate/sources` и сверяются с графом в `TestBoot`).

## Граница с golibinfra

В сервисе живёт только предметная логика и тонкая платформенная склейка; любой переиспользуемый
инфраструктурный примитив (HTTP-клиент, middleware, обёртка хранилища или телеметрии) принадлежит
`golibinfra` (перечень пакетов — README `golibinfra` § Киты версии из `go.mod`). Если нужного
примитива нет, задача решается выпуском в `../golibinfra` → тегом → обновлением зависимости через
`/upgrade` (локальный временный shim допустим только с явного согласия владельца).

## Non-goals (осознанно не делаем)

- **Неуправляемый рой агентов внутри репо** и сложная иерархия микроагентов — надёжность дают чёткие
  машинные границы в правилах и `internal/archtest`, а не дробление контекста.
- **Vector-DB поверх кода** — для навигации по Go-сервису достаточно `ripgrep` и компилятора/AST.
- **Раздутый `CLAUDE.md`** — системное ядро удерживается компактным (≤ 200 строк), детали уходят в
  path-scoped правила и `docs/reference/`.
- **Кастомные форматы правок** вместо нативного редактирования файлов.
