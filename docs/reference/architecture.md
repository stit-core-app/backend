# Architecture

Каталоги, слои бизнес-домена, ports/adapters, события, граница с golibinfra. Path-scoped правила
(`.claude/rules/*`) держат terse-инварианты и ссылаются сюда за «как и почему».

## Каталоги

| Каталог | Что в нём | Что импортирует |
|---|---|---|
| `internal/domain/<d>/` | бизнес-код домена: слои ниже | `internal/platform`, `pkg`, киты; чужой домен — только `module/` |
| `internal/domain/<d>/infra/<kit>/` | адаптер порта домена к киту, внешнему каналу (почта, платёжный провайдер) или клиенту из `pkg/` | корень своего домена, кит, клиент |
| `internal/platform/` | клей сервиса, общий доменам: конфиг и prod-гард (`config`), сессия (`authgate`), строгий лимит `/api/auth/*` (`authlimit`), личность (`identity`), outbox доменов (`events`) | `pkg`, киты; доменов не знает |
| `pkg/` | правила и типы сервиса без I/O, общие доменам (`policy`, `paging`, `outcome`); сгенерированные клиенты (gRPC, OpenAPI) — вывод генератора `make gen`, их зовёт `infra/` домена: генератор и его каталог в archtest `TestGeneratedHeaderOnlyInGeneratorOutput` заводит правка гейта | `pkg`, киты |
| `cmd/` | входы: `api`, `migrate`, `seed-admin` | всё |
| `internal/testkit/`, `internal/archtest/` | тестовая обвязка и машинные правила раскладки | — |

Generic-примитив, нужный не только этому сервису (HTTP-клиент, middleware, «kit»), — в golibinfra
(§ Граница с golibinfra). Других каталогов в `internal/` нет, а пакет `pkg/` (и подпакет — тоже) — строка перечня
`pkgPackages` настроек archtest (`internal/archtest/layout_settings_test.go`): новый пакет без неё — отказ
`TestLayout`, generic-примитив виден в диффе настроек.

## Слои домена

Каждый домен `internal/domain/<name>/` — изолированный bounded context:

```
<domain>/
├── entity.go        доменные типы (User, Session); без инфраструктуры
├── dto.go           input/output типы usecase (не HTTP-DTO)
├── errors.go        sentinel-ошибки: var ErrNotFound = errors.New(...)
├── events.go        outbox-эвенты: payload-типы + unexported subject-const
├── policy.go        authorization + чистые правила; решения без I/O
├── usecase.go       бизнес-логика; зависимости через интерфейсы (порты)
├── trusted.go       операции для других доменов без policy (Trusted)
├── metrics.go       метрики для алертов (biz_<domain>_*_total); nil-safe Record*
├── config.go        Config домена из окружения (его собирает module/ из *config.App)
├── delivery/http/   huma/v2 + chi: handler.go, dto.go, view.go
├── delivery/nats/   NATS-subscriber (опц.): handler.go, dto.go
├── infra/postgres/  repository.go + queries/*.sql + db/ (sqlc, read-only)
├── infra/<kit>/     адаптер порта домена к киту (infra/jwt, infra/bruteforce)
└── module/          module.go (fx) + adapters.go (cross-domain)
```

| Тип кода | Где |
|---|---|
| Доменные типы | `entity.go` |
| Ошибки (sentinel) | `errors.go` |
| Логика | `usecase.go` |
| Операции для других доменов (без policy) | `trusted.go` |
| Authorization + чистые валидационные правила | `policy.go` |
| Outbox-события | `events.go` |
| Domain-метрики для алертов (bizmetric) | `metrics.go` |
| HTTP handler / DTO / mapping | `delivery/http/{handler,dto,view}.go` |
| sqlc-запросы / repository | `infra/postgres/queries/*.sql`, `repository.go` |
| Адаптер порта к киту | `infra/<kit>/` |
| fx-wiring / cross-domain адаптеры | `module/{module,adapters}.go` |

### Обязательность файлов

Файл существует, только если существует его содержимое — пустышек-плейсхолдеров нет.
Условия существования:

| Файл | Когда обязателен |
|---|---|
| `entity.go`, `errors.go`, `usecase.go`, `module/module.go` | всегда |
| `metrics.go` | у домена есть сигнал, на который ставят алерт (исходы входа, повтор refresh, перебор адресов запросами сброса); счётчиков операций «на всякий случай» нет |
| `config.go` | у домена есть настройка из окружения: тип `Config`, его собирает модуль домена из `*config.App` (образец — `verification.Config`) |
| `dto.go` | есть хоть один Input/Output-тип (метод с 1–2 скалярами обходится без DTO) |
| `policy.go` | есть authenticated actor (authorization) **или** чистые правила валидации домена (общее для доменов правило пароля — `pkg/policy`) |
| `events.go` | домен публикует хотя бы одно outbox-событие; вместе с ним — `infra/outbox/outbox.go` |
| `delivery/http/view.go` | есть хоть один response с телом (mapping entity → view) |
| `delivery/nats/` | домен подписан хотя бы на один subject |
| `trusted.go` | другой домен берёт данные или действия домена через порт |
| `module/adapters.go` | у домена есть хоть один cross-domain порт с логикой маппинга |

Мёртвый слой (тип/файл без потребителя) не хранится «на будущее» — удаляется, история в git.

### Что запрещено класть в каждый слой

| Файл | Запрещено |
|---|---|
| `entity.go` | любой I/O, импорт `infra/`/`delivery/`/китов: только stdlib, `internal/platform/identity` и `pkg/policy` |
| `policy.go` | I/O, импорт `infra/`/`delivery/`; только чистые решения (`pkg/policy.Decision` / bool) |
| `dto.go` | huma-теги, json-теги транспорта (это `delivery/http/dto.go`), методы с I/O |
| `errors.go` | всё, кроме sentinel-`var` и error-типов домена (отказ policy — общий `policy.ForbiddenError` из `pkg/policy`) |
| `events.go` | всё, кроме payload-типов и unexported subject-констант |
| `usecase.go` | прямой транспорт: `httpkit`/`natskit`/huma/`net/http`; ctx-геттеры транспорта — только через `internal/platform/identity`; inline-константы правил (место — `policy.go`); новые ошибки — `errors.New`, `var Err…`, свой тип, `fmt.Errorf` без `%w` (место — `errors.go`; archtest) |
| `delivery/*` | бизнес-решения (все ветвления — в usecase), импорт чужих доменов и своего `infra/`; из своего корня — порты, usecase, `Trusted` и их зависимости (данные — можно); пакеты golibinfra, кроме транспорта, лога и helpers без I/O, `database/sql` и pgx; подпакеты, кроме `mocks` (archtest) |
| `infra/postgres` | бизнес-логика в SQL (сложные CASE-ветвления политик); запросы держат CRUD/фильтры |
| `module/` | бизнес-логика и обёртки китов (место — `infra/<kit>/`); только wiring + маппинг типов/ошибок между доменами |

Правила входа archtest читают импорты и имена корня (`TestDeliveryReachesUsecaseOnly`): хранилище, которое
прячет пакет `internal/platform` или `pkg/`, они не видят — его держит ревью. Киты, которые видит вход, —
перечень `deliveryKits` в `internal/archtest/layout_settings_test.go`, файле сервиса: кит, законно нужный входу
форка, — строкой там, без правки файлов шаблона.

### Канон именования

- **Domain-DTO** (`dto.go`): `<Op>Input` / `<Op>Output` (`LoginInput`, `RegisterInput`); вход usecase — значением.
  Вспомогательные value-типы и итог нескольких операций — описательно (`ListFilter`, `auth.Session` у `Login` и
  `Refresh`); страница списка — общий `paging.Page` (`pkg/paging`), он же встраивается во вход list-операции huma.
  Output-DTO заводится, когда результат ≠ entity и ≠ скаляр. Поле HTTP-DTO — тип провода (`string`, `*string`), в
  тип домена его переводит хендлер.
- **События** (`events.go`): `<Aggregate><PastEvent>` (`UserRegistered`,
  `EmailVerificationRequested`); payload — без json-тегов (wire = Go-имена; смена формата =
  новый subject `.v2`, первая версия — без суффикса), timestamp-поле — `At time.Time`. Subject — unexported const
  `subject<Event>` рядом с payload-типом.
- **Sentinel** (`errors.go`): `Err<What> = errors.New("<domain>: <lowercase text>")`.
- **HTTP-DTO** (`delivery/http/dto.go`): `<Domain><Op>Input/Output` — глобально уникальные
  имена (huma registry, см. ниже). Response-envelope — `Body.Data` (`json:"data"`); списки —
  `data` + `total`.
- **OperationID**: lowerCamel `<verb><Noun>` (`loginUser`, `listUsers`), уникален глобально.
  Path-префикс и `Tags` роута могут не совпадать с доменом-владельцем (регистрация живёт в
  `user`, но путь `/api/auth/register`): владелец = тот, чей usecase вызывается.
- **Метрики** (`metrics.go`): первый аргумент bizmetric — имя домена = имени пакета
  (`biz_<domain>_<event>_total`); struct `Metrics`, конструктор `NewMetrics(m metric.Meter) *Metrics`,
  все `Record*` — nil-safe. Исход (метка `result`) — `outcome.Result`: общие исходы — `pkg/outcome`,
  особые для домена — переменные `outcome.New(…)` в `metrics.go`; строка вместо исхода не
  компилируется. Экспорт — `telemetry.Module` в `cmd/api`: при `OTEL_SDK_DISABLED=true` сигналы не
  уходят; запись метрики тест сверяет провайдером теста (`metrictest.NewProvider`).
- **Repository**: создание — `Insert*` (не `Create*`), sqlc-аннотации — `Insert<Entity>`.

### Разбиение переростков

Рукописный файл кода (не `*_test.go`) > ~400 строк — сигнал к разбиению по потокам: `usecase_<flow>.go`,
`handler_<op>.go`. Порты, `UsecaseDeps`, `Usecase`, `NewUsecase`
остаются в `usecase.go`. Разбиение — внутри пакета, без смены API.

### Usecase-канон

- Порты-интерфейсы объявлены в `usecase.go` сверху; зависимости — `UsecaseDeps{fx.In}`;
  конструктор `NewUsecase(d UsecaseDeps)`; хвост deps в порядке `Audit?, Log, Clock, Metrics`.
  `Usecase` хранит deps целиком (`type Usecase struct{ d UsecaseDeps }`, обращение `uc.d.Repo`):
  зависимость названа один раз, забыть её присвоить нельзя.
- Named returns не используются (линтер `nonamedreturns`).
- Метод за операцией под Security (без `httpkit.Public`) спрашивает policy до чтения и записи — сам или своим методом
  (`uc.d.Policy.Can…`); без policy — только чтение самого вызывающего: его `UserID` из `identity.From` — аргумент
  вызова порта зависимостей (`Me`, `auth.ChangePassword`). Чтение своего по такому ключу policy может и опередить:
  квоту по своим записям (`ListOwn(ctx, caller.UserID)`, затем `CanCreateMore(ctx, caller, len(own))`) решает policy
  после него, а чужого оно не выдаёт. Форму и порядок держит archtest
  `TestSecuredOperationsAskPolicy` (как он узнаёт операцию, policy и ключ вызывающего — комментарий теста), решение —
  тест usecase и ревью: archtest не видит ответа policy, который метод спросил и не проверил, и того, что ещё читает
  метод без policy помимо вызова с ключом.
- Ресурс с владельцем («автор или админ»: заметка, заказ): policy решает видимость до чтения — `CanSeeAll(ctx,
  caller)`, без id; запрос берёт владельца параметром: свои — `caller.UserID`, право видеть все — без фильтра. Чужое
  запрос не находит — `ErrNotFound` (404), как несуществующее; прочитать и сверить `OwnerID` (403) — выдать, что
  ресурс есть.

  ```go
  func (uc *Usecase) Get(ctx context.Context, id string) (*Note, error) {
      caller, ok := identity.From(ctx)
      if !ok {
          return nil, &policy.ForbiddenError{Reason: "no identity"}
      }
      owner := caller.UserID
      if uc.d.Policy.CanSeeAll(ctx, caller).IsAllowed {
          owner = "" // любой владелец
      }
      return uc.d.Repo.GetByID(ctx, id, owner) // чужое — ErrNotFound
  }
  ```
- Метод с метрикой пишет исход ровно раз на любом пути: исход возвращает внутренняя функция
  (`Login` → `login`), запись — одна, в публичном методе.
- Security-значимые операции (вход, выход, повтор refresh, смена и сброс пароля, verification, admin от seed-admin)
  пишут `audit` из usecase одним хелпером домена (`uc.audit`: время; IP клиента и ID запроса
  auditkit берёт из ctx) — в записи ID учётной записи, не адрес. Выход пишет владельца закрытой
  сессии — его отдаёт хранилище сессий; повтор и неизвестный токен — без записи. Попытка входа на
  неизвестный адрес и блокировка guard'а — только исход в метрике:
  след таких отказов по клиенту (IP, частота) — access-лог прокси перед сервисом.
  Техническая запись канала (факт доставки письма) — в его адаптере.
- Изменение, после которого прежняя сессия жить не должна (блокировка, удаление, смена роли или
  пароля), пишет строку `users` и той же транзакцией закрывает все сессии пользователя (`RevokeAll`
  хранилища authnkit/session): домен user — в `Update`, `Delete` и `Trusted.UpdatePassword` (её берут
  смена и сброс пароля) и `EnsureAdmin` (вход `cmd/seed-admin`). Вход открывает сессию в транзакции, которая
  держит строку пользователя (`FOR SHARE`, `Trusted.LockByID`), и сверяет пароль, роль и статус с
  проверенными: изменение, успевшее за проверку пароля, отказывает во входе, начатое позже ждёт коммита
  сессии и закрывает её. Обновление проверяет, пускают ли пользователя, после ротации. Ссылка сброса пароля
  хранит версию учётной записи на момент письма, и подтверждение пишет пароль при ней: ссылку, выданную до
  изменения учётной записи, оно гасит (`verification.ConfirmPasswordReset`).
- Пароль проверяет и хэширует `authnkit.Hasher` с очередью вычислений: полная очередь — `authnkit.ErrBusy` сразу. На
  любом пути пароля (вход по известному, неизвестному и заблокированному адресу, смена, регистрация, сброс,
  `user.EnsureAdmin` команды `seed-admin`) usecase отдаёт `ErrBusy` своего домена с ошибкой кита в цепочке
  (`fmt.Errorf("%w: %w", ErrBusy, err)`): ответ — 503 `<ДОМЕН>_BUSY` с `Retry-After`, на входе — один всем путям, отказ
  не различает учётные записи. Попытку guard'а, учтённую до проверки, вход и смена пароля на `ErrBusy` возвращают
  (`LoginGuard.Refund`, ctx без отмены) — только её: без возврата повторы 503 под потоком блокировали бы честного
  пользователя, а возврат проверенной дал бы перебору лишнюю попытку.
- Обновление сессии — ротация refresh-токена кита (authnkit/session). Повтор погашенного токена не позже
  `SESSION_RETRY_WINDOW` после ротации, пока следующий не использован, — клиент, чей ответ потерян: кит выдаёт новый
  токен и гасит выданный прежде (`authn_session_rotations_total{result="retry"}`), исхода `reused` и аудита нет —
  алерт кражи на него не срабатывает. Прочий повтор — `*session.ReusedError`: сессия закрыта, аудит `refresh_reused`,
  исход `reused`.
- IP клиента из ctx (`identity.IPFrom`; его кладёт цепочка httpkit) — только `internal/platform/identity`.
- ID, которые создаёт код (не БД), — `idkit.NewV7()`.

## Ports & adapters (cross-domain)

`internal/archtest` (`TestLayout` — вызов `archkit`, шаг тестов) строго изолирует бизнес-домены: для
любого каталога `internal/domain/*`, включая ещё не созданные, импорт чужого домена запрещён —
без перечисления доменов в конфигах. Исключения: `module/` (адаптеры; чужой домен — только
корневым пакетом) и `*_test.go`. Там же держатся слои: `delivery` не импортирует `infra`,
`infra/postgres/db` — только `infra/postgres`, корень домена — ни своих подпакетов, ни
транспорта, драйверов и I/O ОС (в том числе через `pkg/`), `infra/outbox` — только свой `module/`
и `cmd/migrate`, моки —
только из тестов; вне доменов домен импортирует только `platform` и `pkg`, а они — только друг
друга (другой пакет стал бы мостом в обход портов). Когда домену A нужны данные из B —
объявляешь **порт** (интерфейс) в A (`usecase.go`) и **адаптер** в `A/module/adapters.go`,
который оборачивает B. Адаптер в `module/` имеет право импортить B; usecase — нет. Cross-domain
DTO в порте — локальные (не re-export из B).

Канон адаптера:

- **Поставщик отдаёт `Trusted`** (`trusted.go`): операции для других доменов без policy —
  решение принял вызывающий. Методы с policy (`Usecase`) — только входам самого домена (HTTP,
  NATS); `Trusted` берут только адаптеры `module/` потребителей, свой `module/` лишь провайдит
  `NewTrusted` (archtest `TestTrustedOnlyInModules`). Ошибки `Trusted` — по методам: `TrustedErrors` — карта
  «метод → ошибки»; что метод отдаёт ровно свою строку, держат тест `Trusted` (исходы порта на каждом методе,
  перечень методов теста и ключи карты сверены с типом через `reflect`) и archtest `TestTrustedErrors` (`return`
  в методах `Trusted` любого файла корня), что каждая переводится — тест адаптера: адаптер только для чтения не
  переводит ошибку записи. Ошибку сущности, которую новый метод `Trusted` отдаёт на входе вне теста, держит ревью.
- **Identity-closure** (`func(u *user.Usecase) userhttp.Usecase { return u }`) — только внутри
  домена: delivery-порт своего usecase. Порт между доменами closure не реализует — чужие
  sentinel'ы уйдут потребителю без маппинга (archtest `TestLayout`).
- **Типовой адаптер** — тип **и его конструктор** в `adapters.go`, поверх `Trusted` поставщика, не его `Usecase`;
  `adapters.go` видит то же, что корень домена (типы `pkg/` порта — да), — кит, драйвер и клиент живут в
  `infra/<адаптер>` (`module.go` — `Module` и привязки в один `return`; archtest `TestModulesOnlyWire`); один тип на
  домен-поставщика реализует все порты потребителя к нему и объявляет каждый метод сам: структура со встроенным типом
  чужого домена отдала бы порту его методы и ошибки как есть (archtest `TestModulesEmbedNoForeignTypes`).
- **Порт домена привязывает сам домен** (его `module/`, конструктор `infra/`): привязка в `cmd/` или чужом
  `module/` отдала бы порту чужой тип мимо адаптера. Домены знают друг друга адаптерами `module/`, и этот граф
  ацикличен: двустороннюю нужду закрывает событие (archtest `TestDomainDependencies`).
- **Sentinel-маппинг исчерпывающий:** каждая ошибка методов `Trusted`, которые зовёт адаптер
  (`TrustedErrors[метод]`), → sentinel потребителя (`user.ErrConcurrentUpdate` → `auth.ErrConcurrentUpdate`),
  usecase-потребитель не может `errors.Is` по чужим sentinel'ам (archtest); тест адаптера идёт по строке
  вызываемого метода на каждом своём методе, перечень его методов сверен с методами адаптера через `reflect` —
  новый метод без строки роняет тест. Чужую ошибку, узнанную по тексту (`err.Error()`), держит ревью.
- **Порт переносит решения, не сырьё:** вычисленное свойство — метод сущности поставщика
  (`CanLogin()`), в адаптере нет условий по полям поставщика.
- Времени в адаптерах нет: `clockkit.Clock` инжектится так же, как в usecase.

## fx

Граф сервиса — `service` в `cmd/api/main.go`: его запускает `main`, его же собирают
`TestFxGraphValidates` (статический граф, `fx.ValidateApp`) и `TestBoot` (конструкторы, Invoke и
хуки на контейнерах).

- **Модуль** — `fx.Module` на пакет (доменный `module/`, пакет платформы, `cmd/api`); имя — путь
  пакета от корня репо (`internal/domain/user/module`).
- **Привязка к порту** — тип результата провайдера. Свой конструктор возвращает порт
  (repository, policy, адаптер); тип, который реализует несколько портов или приходит из кита,
  привязывает identity-closure (`func(u *user.Usecase) userhttp.Usecase { return u }`,
  `func(j *authnkit.HS256JWT) authnkit.JWTSigner { return j }`). `fx.As` не используется
  (archtest), `fx.Annotate` — только для тегов `name:` и `group:`. Порт входа (интерфейс пакета
  `delivery/<транспорт>`) получает только usecase своего домена — такой closure в его `module/`: порт над
  репозиторием, `Trusted` или хранилищем кита отдал бы входу операции мимо policy. Другого упоминания порта
  вне входа нет — ни поля `fx.Out`, ни алиаса, ни параметра; экспортируемый тип-функция пакета входа вне входа —
  тоже отказ: портом он не служит, к usecase его не привязать (archtest `TestDeliveryPortsBoundToUsecase`).
- **Конфиги** — конфиг кита читает его `<kit>.NewConfig` (`kitConfigs` в `cmd/api`), конфиги
  самого приложения — структура `App` (`internal/platform/config`). Вне `APP_ENV=dev` старт не
  пускает небезопасное — `config.Guard` по группе проверок `config.ProvideUnsafe`: cookie без Secure, логи без
  маскирования, docs, access-токены без `JWT_AUDIENCE` и ключ подписи из примеров окружения (`.env.example`,
  `test/stack`; тест сверяет их с файлами) — проверки `config.Module`, настройка домена — его проверка в `module/`
  (skill `scaffold`, вариант env § 3); лог-mailer — его конструктор (`verification/infra/logmail`).
  `context.Context` граф не провайдит: свой ctx компонент получает от хука или запроса. ctx,
  доступный корню графа, ловит `TestFxGraphHasNoContext`; именованный и `fx.Private` он не видит.
- **Порядок хуков** держит httpkit: сервер слушает после OnStart всех модулей и гасится первым.
  Условие — `httpkit.Module` на верхнем уровне `fx.New`, `registerHTTP` — внутри `fx.Module`
  (`httpModule`): Invoke модулей fx выполняет раньше корневых. Порядок проверяет `TestBoot`.
- **Таймауты** — явные `fx.StartTimeout`/`fx.StopTimeout`. `StopTimeout` (`stopTimeout`, 30s) —
  общий бюджет хуков остановки: HTTP — пауза `HTTP_SHUTDOWN_DRAIN_DELAY` (`/ready` уже 503) и
  дообработка запросов `HTTP_SHUTDOWN_TIMEOUT` — берёт не больше ⅔ (httpkit), хуки после него — остаток:
  каждый ждущий хук кита (дренаж подписки NATS, закрытие шины, пул, telemetry) — ⅔ того, что осталось к
  нему; `NATS_DRAIN_TIMEOUT` — потолок закрытия шины, а не гарантия: после HTTP на все 20s подписке
  достаётся до 6,7s (обработчикам отменяется ctx, WARN кита). Env, который в бюджет не помещается (HTTP
  больше 20s, `NATS_DRAIN_TIMEOUT` больше 10s), — ошибка старта (`checkStopBudget`); поднимаете их —
  поднимите и `stopTimeout`.
- **События fx** — в лог сервиса через `logkit.FxLogger` (sink — из `logkit.Config`): отказ старта —
  JSON-запись ERROR, а не текст консоли fx (`TestMainLogsStartFailure`); паника конструктора или
  Invoke — ошибка старта (`fx.RecoverFromPanics`).
- **Группы** — `httpkit.security_scheme`, `healthkit.probes`, `timerkit.jobs` (через
  `timerkit.ProvideJob`), `pgkit.migrations`; свои middleware и правки huma — одним значением
  `httpkit.Middlewares` и `httpkit.HumaConfigs` (порядок задаёт приложение). Per-domain outbox
  (`events.OutboxFor`) включается внутрь доменного `fx.Module`: `fx.Private` скоупит publisher.
- Кит без потребителя в граф не подключается: модуль без него либо работает на старте ни для кого,
  либо молчит. flagkit, natskit, cachekit, tzkit и storagekit проверяют конфиг (natskit и cachekit —
  ещё и связь); хранилище кита (`<kit>/pgstore`) сверяет свою схему (`pgkit.ErrSchema`), а его job
  (cleanup сессий и антибрутфорса, outbox) через `timerkit.jobs` строит хранилище с конфигом — сервис
  требует рабочий конфиг, живой бэкенд и миграции ни для кого. У кита из одних провайдеров конструктор
  без потребителя не выполняется: его env молча ничего не меняет.

## HTTP DTO naming (huma)

huma собирает все DTO-структуры всех доменов в одну OpenAPI schema registry по имени
Go-типа. Два домена с одинаковым `ListOutput` → коллизия `ListOutputBody` → panic. Поэтому
имена publicly-named DTO в `delivery/http/dto.go` — domain-specific: `EventListOutput`,
не `ListOutput`. Inline `Body struct{...}` именуется по Outer-типу — уникальность Outer
гарантирует уникальность Body. Префикс домена, уникальность и envelope `data` экспортируемых
типов провода `delivery/http` — структура с полем `Body` или тегом провода у поля (`json`, `path`, `query`, `header`,
`cookie`, `form`), тип в её полях и именованный тип не структуры — держит archtest `TestHTTPTypes`; `Handler`, конфиг
хендлера и другие структуры вне провода, интерфейсы и типы-функции в схемы не попадают.

Операцию регистрирует вызов `huma.Register` (поток — `sse.Register`) в `delivery/http` своего домена, хендлер —
метод, функция или литерал этого пакета: правила таблиц ошибок и policy читают его, а операция в
`internal/platform`, подпакете, регистрация значением-функцией или обёрткой и хендлер-декоратор или из другого
пакета их бы обошли. Короткие формы huma (`huma.Get` и соседи) не используются,
подписку на события заводит `natskit` в `delivery/nats` (archtest `TestInputsRegisterInDelivery`,
`TestDeliveryPackages`); подписку методом шины мимо функций natskit archtest не видит — ревью.
`Register` пакетов доменов зовёт одна функция — `registerHTTP` в `cmd/api/http.go`; там же middleware сервиса
(`middlewares`): `Cache-Control: no-store` у ответов `/api/*` и строгий лимит клиента на `/api/auth/*`
(`authlimit.Middleware`). Открытая
операция помечена `httpkit.Public(op)`: операция без `Security` и без пометки, дубль метода и пути
(huma и chi молча перезаписали бы маршрут) — ошибка старта (httpkit, `Server.CheckRoutes`), дубль
`OperationID` — паника huma. Операция, которая выдаёт сессию запросу без неё (вход), — ещё
`httpkit.IssuesSession(op)`: запрос к ней с чужим `Origin` — 403 `ORIGIN_NOT_ALLOWED`, и cookie сессии он не
получает (§ Контракт ошибок API). По `registerHTTP` же `cmd/api/api_test.go` собирает API без БД и брокера:
он проходит проверку старта, открыты ровно операции `publicOperations`, операции под `Security`
объявляют коды 401 сессии.

## Контракт ошибок API

Ответ-ошибка — `httpkit.APIError` (problem+json, RFC 9457): машинный `code`, `request_id`, у 422 —
`errors[]` полей; 5xx — без причины, она в логе сервиса с тем же `request_id` (контракт кита).

- Ошибка домена — экспортируемый sentinel `Err…` или тип из `errors.go`: тип разворачивается (`Unwrap`) в
  sentinel, и правило sentinel переводит его; неэкспортируемой переменной в `errors.go` нет — правила у неё
  быть не может. Ошибку создаёт только значение `var Err… = errors.New(…)` в `errors.go` — не функция в нём и
  не другой файл корня (`errors.New`, `var Err…`, свой тип); `fmt.Errorf` — только с `%w`: иначе sentinel или
  причина теряются (archtest `TestDomainErrorsInErrorsGo`).
- Общая ошибка из `pkg/` (`policy.ForbiddenError`) переводится правилом таблицы домена, как
  `authgate.ForbiddenRule`; archtest читает только `errors.go` корня — что у общей ошибки есть правило, держат
  ревью и тест хендлера.
- Правило каждой ошибки `errors.go` — одно, переменной `delivery/http`. Таблица домена `<домен>Errors`
  (`httpkit.ErrorMap`) переводит их все, и хендлер отдаёт ошибкой только `nil` или `<домен>Errors.Map(err)` —
  не свою функцию перевода и не `huma.Error…`: ошибка домена не уходит 500 ни на одной операции. `Detail`
  правила — по-русски, законченным предложением с тем, что делать: так же httpkit пишет свои `title`, `detail` и
  сообщения полей huma, а `code` остаётся машинным. 500 — сбой
  порта или кита, который usecase не перевёл в sentinel, и общая ошибка `pkg/` без правила; перевод держит тест
  usecase. Таблица операции из
  тех же правил объявляет при регистрации (`Declare`) коды, которые отдаёт её usecase (`openapi.json`). Оба
  правила держит archtest `TestDomainErrorTables`, сверку таблицы операции с usecase — ручной список теста;
  операция без доменных ошибок таблицы операции не заводит, кроме операции под `authlimit.Prefix`.
- Операция под `authlimit.Prefix` (`/api/auth/*`) объявляет отказ строгого лимита клиента — правило
  `authlimit.Rule` (429 `RATE_LIMITED`) в своей таблице, без доменных ошибок — таблица из него одного: отказ
  отдаёт middleware, и при выключенном общем лимитере (`HTTP_RATE_LIMIT_RPS=0`) без правила контракт его бы не знал;
  у операций вне префикса правила нет (`TestHTTPOperations` собирает API без общего лимитера).
- Ответы, которые кит отдаёт сам, он и объявляет у операций, где их отдаёт: 429 `RATE_LIMITED` общего лимитера с
  обязательным `Retry-After`, 503 `REQUEST_TIMEOUT` дедлайна запроса, 413 `BODY_TOO_LARGE` у операции с телом,
  `WWW-Authenticate` у 401 операции под `Security`, у `/ready` — 503 с телом готовности; код кита — после кодов
  таблицы, без повтора. В `openapi.json` их переносит `make gen`.
- Код — `<DOMAIN>_<WHAT>`; разный смысл — разная ошибка домена: неверный пароль входа
  (`ErrInvalidCredentials`, 401) и старый пароль смены (`ErrWrongOldPassword`, 422 поля
  `body.old_password`: сессия цела).
- Ошибка поля — 422 с `Field`: та же форма, что у валидации huma.
- 401 `UNAUTHORIZED` (нет или битый cookie) и 401 refresh — «войти заново», 401
  `AUTH_ACCESS_EXPIRED` — «обновить сессию» (`POST /api/auth/refresh`), 403 `FORBIDDEN` — «нет
  прав». Операцию под cookie регистрирует `authgate.Secured(op)`: Security и коды 401 сессии в
  OpenAPI.
- 403 `ORIGIN_NOT_ALLOWED` — изменяющий запрос (не `GET`, `HEAD`, `OPTIONS`, `TRACE`) с cookie сессии
  (`access_token`, `refresh_token`) без `Origin` из `HTTP_CORS_ORIGINS`: страница соседнего адреса того же сайта
  шлёт cookie same-site, и `SameSite=Strict` её не останавливает. Проверку держит httpkit до тела, auth и хендлера,
  на любом пути; cookie называет `authgate` (`httpkit.SessionCookies` в графе сервиса и спецификации — 403 в OpenAPI
  каждой изменяющей операции), без адреса в `HTTP_CORS_ORIGINS` сервис не стартует. Запросу без cookie сессии
  Origin не нужен, кроме входа: операция, которая выдаёт сессию (`httpkit.IssuesSession` у `loginUser`), отвечает
  тем же 403 запросу с чужим `Origin`, хоть cookie сессии в нём нет, — подделка входа (`SECURITY.md`); вход без
  `Origin` проходит только с JSON (клиент вне браузера).
- 409 — свой код конфликта у каждой причины; 429 и 503 — `Retry-After` из `RetryAfter()` ошибки в цепочке
  (`auth.LockedError`; `authnkit.ErrBusy` под `ErrBusy` домена).
- Ошибка, которую usecase переводит сам (ошибка порта), тоже имеет правило: если перевод пропадёт,
  клиент получит код, а не 500.

## События и messaging

Отдельного worker-процесса нет: HTTP, outbox-drain, NATS-subscribers, background jobs —
в одном бинаре `cmd/api` через одну fx.Lifecycle.

- **Outbox (per-domain).** Событие пишется в БД в одной транзакции с основным изменением
  (`pgkit.Transactor.WithTx` → `outboxkit.Publisher.Publish(txCtx, subject, payload)`). Каждый
  домен-публикатор держит свой transactional-outbox (таблица `outbox_<domain>`: Outbox +
  Publisher + drain-job + партиции/retention + backlog-gauge'и — `outboxkit.Instance`) через
  `events.OutboxFor` (`internal/platform/events`), включённый в его `module.Module`
  (`fx.Private` скоупит publisher доменом); фабрику store'ов даёт `events.Module`
  (`pgstore.FactoryModule`). Drain батчами публикует в
  JetStream через `natskit.StreamBus` (PubAck-гарантия; id строки уходит как `Nats-Msg-Id` →
  переотправка на ретрае дедуплицируется стримом); published метятся только подтверждённые.
  Subject — литерал `<domain>.events.<event>`; источник его не экспортит. Poison-строка
  (исчерпан `OUTBOX_MAX_ATTEMPTS`) метится dead и больше не вычитывается.
- **Subscriber'ы in-domain.** Durable JetStream-консьюмеры в `<consumer>/delivery/nats/`
  рядом с `delivery/http/` — равноправные «входы» в usecase (`natskit.SubscribeOnStart` +
  `natskit.SubscribeStreamJSON`: стрим+durable, подписка в OnStart, `Drain` в OnStop; ошибка
  подписки и выключенный JetStream валят старт). Объявляют
  **локальный** payload-DTO (archtest запрещает импорт домена-источника); что он сходится со
  схемой поставщика, держит контракт-тест consumer'а (`delivery/nats/contract_test.go`: событие
  usecase поставщика в JSON outbox → подписки consumer'а, и каждой подписке `Register` —
  событие поставщика: `bus.Subscriptions()`); подписка без такого теста и событие поставщика из этого репо,
  записанное в нём рукой (кроме прежней версии с «снять в релизе …»), — отказ archtest
  `TestSubscriptionsHaveContractTest`. Регистрируются в `module/module.go` consumer'а.
- **Idempotency.** JetStream = at-least-once → subscriber обязан быть идемпотентен (unique-индекс
  + `ON CONFLICT`, `UPDATE … WHERE status='pending'`, idempotency-key). Не «вряд ли задвоится».
  Внешний эффект не теряется: схема помнит, выполнен ли он (`sent_at`), повтор выполненный
  пропускает, невыполненный повторяет; ключ — событие или состояние агрегата, и запись с завершённым
  жизненным циклом повтор эффекта не открывает — канон `verification.IssueEmailVerification`. Poison у
  consumer'а — `NATS_JS_MAX_DELIVER` доставок, затем Term и ERROR «jetstream message dead» (natskit; копия в DLQ —
  только с `NATS_JS_DLQ_SUBJECT`); ожидаемый повтор пишет ERROR «jetstream handler error» на каждую доставку.
- **Jobs.** Периодические задачи без события-триггера — `timerkit.Job`, регистрируются
  `timerkit.ProvideJob` в модуле-владельце и гоняются `timerkit.Module` той же fx.Lifecycle; тело job'а — метод
  usecase с тестом. Образец — `verification.purge_links` (`verification/module/module.go`, `Usecase.PurgeLinks`).
  Обслуживание kit-таблиц приходит с модулями китов (`bruteforcepg.Module` и `sessionpg.Module` —
  cleanup, `outboxkit.Instance` — drain/партиции/retention, `auditpg.RetentionModule` — срок хранения
  `audit_log`, `AUDIT_RETENTION_DAYS`); свой job поверх kit-таблицы не пишется.
- **JetStream-стримы.** drain и subscriber'ы требуют включённого JetStream
  (`NATS_JETSTREAM_ENABLED=true`) и стримов, покрывающих subject-префиксы доменов
  (`NATS_JS_STREAM_NAMES`, напр. `user,verification` → `user.>`/`verification.>`). Без стрима
  подписки или публикатора старт падает: `events.OutboxFor` объявляет subject'ы домена
  (`outboxkit.WithSubjects`), и Publish чужого subject'а — ошибка.
- **Таблицы.** `audit_log`/`bruteforce_attempts`/`outbox_<domain>`/`authn_sessions` — схему держит
  golibinfra-kit (`auditpg.Migrations`, `bruteforcepg.Migrations`, `sessionpg.Migrations`,
  `outboxpg.TableMigrations(Table)` из `infra/outbox/outbox.go`); источники перечислены в
  `cmd/migrate` (`sources.Kits`: отдельный бинарь графа сервиса не собирает — `TestBoot`
  сверяет список с kit-таблицами графа, группой `pgkit.migrations`), таблица версий у каждого
  своя (`schema_migrations_<source>`, приложение — `schema_migrations_app`). Default-таблица
  `outbox` не используется.

Terse-инварианты — `.claude/rules/{events-and-messaging,domain-architecture,sqlc-and-migrations}.md`.

## Граница с golibinfra

Доменная логика — сюда; переиспользуемое и инфраструктурное (generic util, HTTP-клиент,
middleware, kit-подобный примитив) — в `golibinfra`: шаблон остаётся тонким слоем над общей
платформой, а улучшение кита каждый сервис получает bump'ом. Нужный кит ищи в README golibinfra
§ Пакеты версии из `go.mod`. Нет нужного — один путь: план в `../golibinfra` → аннотированный тег
→ bump здесь (skill `/upgrade`); до тега задача ждёт его (план — `blocked`), локальный shim —
только с явным OK юзера.

## Non-goals (осознанно не делаем)

- **Multi-agent swarm** — Cognition + Anthropic Multi-Agent Research caveat про код.
- **Иерархия team-lead→workers** — «share full traces» сложнее в иерархии, чем в едином
  агенте с subagent-изоляцией.
- **Десятки специализированных агентов** — успех = чёткие границы в *правилах*, не
  множественность *агентов*.
- **Vector-DB retrieval** — ripgrep + `gopls` достаточно для Go-репо.
- **Bloated CLAUDE.md** — bloat снижает adherence; лимит 200 строк.
- **JSON-wrapped edit-формат** — нативный string-replace через Edit.

Это present-state policy (триггер пересмотра — обсуждение с владельцем), не история.
