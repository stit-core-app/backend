# Handoff

=== INFRA HANDOFF · stit-core-app/backend ===
WHAT   env сервиса backend (docs/stack/config.md, .env.example). Required: APP_ENV, PG_DSN (секрет), JWT_SECRET
       (секрет, от 32 байт), HTTP_CORS_ORIGINS, NATS_JETSTREAM_ENABLED=true, NATS_JS_STREAM_NAMES=user,
       AUDIT_RETENTION_DAYS=30, OTEL_SDK_DISABLED=true (или OTEL_SERVICE_NAME), вне dev — JWT_AUDIENCE=backend.
       Optional с решённым значением: HTTP_TRUST_PROXY_HOPS=1 (дефолт 0), OUTBOX_RETENTION_MONTHS=0 (дефолт).
       cmd/seed-admin: SEED_ADMIN_EMAIL и SEED_ADMIN_PASSWORD (секрет) — required, SEED_ADMIN_NAME — дефолт Admin
WHY    платформа развёрнута по стеку (/de-template, A.3): контракт env сервиса — .env.example
ACTION сверить environment сервиса backend в compose установки и её .env с этим списком: PG_DSN (пароль базы) и
       JWT_SECRET — в .env, остальное — в compose; SEED_ADMIN_PASSWORD — только окружением запуска seed-admin
WHO    проект (stit-core-app/infra: compose env / .env)
DECIDE дефолты остальных переменных (Optional env в docs/stack/config.md) ок?
RISK   без required-переменной сервис не стартует; без HTTP_TRUST_PROXY_HOPS=1 за Traefik все клиенты делят один
       лимит входа и антибрутфорс по адресу прокси
===

=== INFRA HANDOFF · stit-core-app/backend ===
WHAT   env сервиса backend: NATS_JS_STREAM_NAMES=user (required, стрима verification нет); PASSWORD_RESET_MAIL_PAUSE
       снята — сервис её не читает; почтового сервера и dev-заглушки писем у сервиса нет. Операции API confirmEmail,
       requestPasswordReset и confirmPasswordReset сняты — breaking для клиента, который их зовёт
WHY    домен verification снят (подтверждение адреса и сброс пароля по почте): шаг S2 плана close-registration
ACTION в compose установки — NATS_JS_STREAM_NAMES=user; PASSWORD_RESET_MAIL_PAUSE из окружения убрать; сервис
       стартует с APP_ENV=prod. На шине установки остаются стрим verification и durable verification-* на стриме
       user — их можно удалить
WHO    проект (stit-core-app/infra: compose env)
DECIDE удалять ли стрим verification и durable verification-* на шине установки: подписчика у них нет
RISK   NATS_JS_STREAM_NAMES без user — старт падает («no stream covers subjects»); лишний стрим verification вреда не
       делает
===

=== INFRA HANDOFF · stit-core-app/backend ===
WHAT   миграция 0008_drop_verification_tables, destructive: DROP TABLE password_resets и email_verifications;
       пустая таблица кита outbox_verification и её таблица версий остаются
WHY    домена verification в сервисе нет — шаг S3 плана close-registration
ACTION перед выкаткой на установке проверить, что таблицы пусты: SELECT count(*) FROM password_resets и FROM
       email_verifications. migrate идёт init-контейнером перед api, порядок выкатки обычный
WHO    проект (stit-core-app/infra)
DECIDE оставить ли пустую outbox_verification: сервис её не ведёт и не удаляет
RISK   строки таблиц — одноразовые ссылки из писем — пропадут без возврата: down пересоздаёт таблицы пустыми. DROP
       таблиц со ссылкой на users снимает их триггеры внешних ключей на users и на миг берёт её блокировку: ожидание —
       не дольше PG_MIGRATE_LOCK_TIMEOUT, отказ оставляет версию dirty, и api не стартует
===

=== INFRA HANDOFF · stit-core-app/backend ===
WHAT   операция API registerUser (POST /api/auth/register) снята — breaking для клиента, который её зовёт: ответ
       404; событие user.events.registered.v2 сервис не публикует, подписчиков у него нет. env не меняется
WHY    регистрации в сервисе нет, учётную запись заводит только seed-admin — шаг S4 плана close-registration
ACTION учётную запись установки завести командой seed-admin (SEED_ADMIN_EMAIL, SEED_ADMIN_PASSWORD): в образе
       backend её нет (бэклог seed-admin-image), запуск — из исходников репо; клиент API регистрацию не зовёт
WHO    проект (stit-core-app/infra) и клиенты API (кабинет stit-core-app/frontend)
DECIDE как установка из образов релиза заводит учётную запись, пока seed-admin нет в образе
RISK   установка из образов релиза без seed-admin остаётся без учётной записи: войти в сервис нечем
===

=== INFRA HANDOFF · stit-core-app/backend ===
WHAT   cmd/seed-admin: учётная запись у сервиса одна — если есть запись с другим адресом, команда завершается с
       кодом 1 и ничего не пишет. SEED_ADMIN_EMAIL после первого запуска — адрес этой учётной записи; новый пароль
       и снятие блокировки — запуск с ним. Два запуска разом заводят одну учётную запись: заведение — под блокировкой
       транзакции
WHY    учётная запись одна: seed-admin с другим адресом отказывает — шаг S5 плана close-registration
ACTION SEED_ADMIN_EMAIL в окружении запуска seed-admin не менять после первого запуска; если api ждёт успешного
       завершения seed-admin, другой адрес остановит старт — поправить адрес на адрес учётной записи
WHO    проект (stit-core-app/infra: окружение запуска seed-admin)
DECIDE запускать ли seed-admin на каждом make up установки или только на первом
RISK   другой SEED_ADMIN_EMAIL в окружении — seed-admin с кодом 1; повторный запуск с тем же адресом задаёт пароль
       заново, снимает блокировку учётной записи и закрывает все сессии
===

=== INFRA HANDOFF · stit-core-app/backend ===
WHAT   вход агента: необязательное поле agent (boolean) тела POST /api/auth/login. Вход с agent: true ставит метку
       сессии, её несут access-токены входа и обновлений, записи аудита под сессией. Без поля — вход человека. env не
       меняется, API не breaking
WHY    правки агента отличаются от правок человека по метке входа — план mark-agent-login (S8 онбординга)
ACTION команда установки входит телом {"email", "password", "agent": true}: без Origin, с Content-Type:
       application/json. После выкатки агент входит заново: сессии, открытые до неё, метки не несут
WHO    проект (stit-core-app/infra: команда установки)
DECIDE как команда установки хранит вход и не даёт агенту читать файл входа (docs/stack/auth.md § Вход агента)
RISK   вход без agent: true — сессия человека: правки агента в аудите не отличить от правок человека
===

=== INFRA HANDOFF · stit-core-app/backend ===
WHAT   миграция 0009_agent_sessions: таблица agent_sessions, session_id ссылается на authn_sessions кита с ON DELETE
       CASCADE. Накат ставит на authn_sessions триггеры внешнего ключа, откат их снимает — оба на миг берут её
       блокировку SHARE ROW EXCLUSIVE
WHY    метка входа агента у сессии — план mark-agent-login (S8 онбординга)
ACTION катить в тихое время: миграция ждёт пишущие транзакции authn_sessions (вход, обновление, выход, очистка
       сессий) не дольше PG_MIGRATE_LOCK_TIMEOUT. Порядок — migrate, потом api; откат — сначала api, потом migrate
       down. Версия app dirty на 9 — ремонт: UPDATE schema_migrations_app SET version = 8, dirty = false и повторный
       migrate up
WHO    проект (stit-core-app/infra: выкатка)
DECIDE окно выкатки 0009
RISK   блокировку не взяли за PG_MIGRATE_LOCK_TIMEOUT — версия app остаётся dirty, init migrate падает, api не
       стартует до ремонта. api новее схемы (нет agent_sessions) — обновление сессии отвечает 500 всем. Откат 0009
       стирает метки: живые сессии агента выдают токены без метки, пока агент не войдёт заново
===

=== INFRA HANDOFF · stit-core-app/backend ===
WHAT   образ backend: база — gcr.io/distroless/python3-debian13:nonroot по digest (Debian 13, Python 3.13), без
       shell, pip, git и Chromium. В образе /app (cmd/api) и /seed-admin (cmd/seed-admin, те же version и commit),
       утилита слоя КПО шаблона стратегии v2.1.3 — /opt/layer-tools, PyYAML и jsonschema —
       /usr/local/lib/python3.13/dist-packages. ENTRYPOINT /app, проверка здоровья /app healthcheck, порт 8080,
       USER 65532:65532 — как были. Образ — около 111 МБ (linux/amd64). Образ backend-migrate не меняется
WHY    утилита слоя и seed-admin — в образе бэкенда: план layer-tools-image, шаг S3
ACTION compose установки: учётную запись заводит /seed-admin из образа backend (SEED_ADMIN_EMAIL,
       SEED_ADMIN_PASSWORD), запуск из исходников репо не нужен. Утилиту сервис зовёт подпроцессом с окружением из
       четырёх переменных (HOME=/tmp, LANG и два флага утилиты) на снимке файлов форка во временной папке (TMPDIR,
       по умолчанию /tmp; снимок — до 32 МиБ, после проверки его нет): при read_only: true — tmpfs на /tmp. Процесс
       утилиты — с UID сервиса, /proc/1/environ ему виден: секреты держит то, что код утилиты — из образа, а форк
       приходит снимком без ссылок. user — любой UID с группой не 0: файлы утилиты в образе — root, читают все, пишет
       root. Папку проектов (PROJECTS_DIR) код читает с доменами карт — их блок назовёт её; стек e2e монтирует в
       /projects учебный форк. Паспорт docs/project/services/backend.md — база и состав образа по этому блоку, строку
       про Chromium — по решению о печати PDF (бэклог layer-pdf)
WHO    проект (stit-core-app/infra: compose установки, паспорт сервиса)
DECIDE печать PDF (Chromium): отдельный образ или печать из кабинета; заведение учётной записи из образов релиза —
       /seed-admin образа backend, вопрос блока seed-admin закрыт
RISK   образа в GHCR нет (бэклог ghcr-images): установка из образов не поднимется до публикации; linux/arm64 не
       собран и не проверен. Стратегия на шаблоне с другим номером формата слоя или правленой схемой — загрузка карт
       откажет (ErrFormatVersionMismatch) до образа с новой копией утилиты
===

=== INFRA HANDOFF · stit-core-app/backend ===
WHAT   PROJECTS_DIR (optional) — папка проектов: форки стратегии заказчиков, абсолютный путь; сервис её только
       читает. Пусто — api стартует, подключение проекта и загрузка карт отвечают 503, карты в базе читаются; путь
       не абсолютный, не раскрывается или корень файловой системы — старт api падает. Путь форка — до 1024 байт,
       ссылки внутри папки проектов сервис раскрывает только относительные. Новые операции API под ролью admin, не
       breaking: listProjects и connectProject (GET и POST /api/projects), loadProject (POST
       /api/projects/{id}/load), listMaps (страницами: page, size, total) и getMap (GET /api/projects/{id}/maps и
       /api/projects/{id}/maps/{map}). Путь вне папки проектов и путь без форка — один ответ, 422
       PROJECT_STRATEGY_NOT_FOUND.
       Миграции 0010_projects, 0011_map_folders, 0012_maps и 0013_journals только создают таблицы, внешние ключи —
       к этим же таблицам. Остальной env не меняется
WHY    карты КПО из файлов стратегии — в базе, чтение — по API: план kpo-maps-read (S4 онбординга)
ACTION compose установки: папку проектов смонтировать в api только на чтение, PROJECTS_DIR — путь монтирования
       внутри контейнера (стек e2e: /projects); форки и их файлы должен читать UID 65532. connectProject получает
       путь к форку внутри контейнера. migrate идёт init-контейнером перед api, порядок выкатки обычный
WHO    проект (stit-core-app/infra: compose установки, команда установки)
DECIDE где на хосте лежит папка проектов и куда она монтируется; монтирование на запись — вместе с записью файлов
       карт
RISK   без PROJECTS_DIR проект не подключить и карты не загрузить. Путь форка хранится в базе: сменился путь
       монтирования — загрузка отвечает 503, пока проект той же организации не подключат с новым путём. Нет прав на
       чтение у UID 65532 — 503. Абсолютная ссылка на форк в папке проектов — «форка нет» (422). Откат 0010–0013
       удаляет таблицы карт с данными: карты снова грузят из файлов форка
===

=== INFRA HANDOFF · stit-core-app/backend ===
WHAT   Операции API listUsers (GET /api/users) и deleteUser (DELETE /api/users/{id}) сняты — breaking для клиента,
       который их зовёт. updateUser (PATCH /api/users/{id}), getUser и getMe — на месте
WHY    пользователь у приложения один: агент с его входом через make api мог удалить единственную учётную запись —
       план remove-user-handles
ACTION нет: кабинет зовёт только users/me, команда агента инфры — проекты и карты
WHO    проект (stit-core-app/infra), потребители API
DECIDE —
RISK   через PATCH агент может заблокировать единственную учётную запись (status=blocked); блокировку снимает
       повторный seed-admin с её адресом
===

=== INFRA HANDOFF · stit-core-app/backend ===
WHAT   сервис пишет файлы карт в папку проектов: map.yaml, map.changes.yaml и map.md в docs/xpm/<карта>/ форка —
       временным файлом в той же папке и переименованием, сразу после правки, на старте и раз в
       MAP_FILES_CATCHUP_INTERVAL (optional, дефолт 5m). Git-коммитов сервис не делает. Папка только на чтение —
       правки в базе сохраняются, а запись файлов отказывает в лог «map files not written» на каждом прогоне
WHY    запись правок кабинета в файлы стратегии (BE-08): файлы на компьютере — главная копия карт
ACTION в compose установки смонтировать PROJECTS_DIR на запись (без :ro) и запускать api от UID и GID человека,
       которому принадлежат форки: файлы получат его владельца; doctor установки — проверка записи в папку
       проектов; README и паспорт — запись вместо «только чтение»
WHO    проект (stit-core-app/infra: compose установки, doctor, README)
DECIDE оставить дефолт MAP_FILES_CATCHUP_INTERVAL=5m или задать свой
RISK   без записи файлы отстают от базы, а правки кабинета видны только в нём; папка проектов не того владельца —
       запись отказывает с отказом прав, файлы отстают
===

=== INFRA HANDOFF · stit-core-app/backend ===
WHAT   env APP_DATA_DIR (optional, абсолютный путь; в образе — папка /app-data, владелец 65532:65532): папка данных
       приложения. В APP_DATA_DIR/projects/<организация>/ сервис держит встроенный проект — кладёт файлы карт описи
       образа (/opt/builtin), которых нет в базе, и схемы слоя, загружает карты в базу, пишет туда правки учебных
       карт. Джоб exchange.builtin_project — на старте и раз в MAP_FILES_CATCHUP_INTERVAL. Без APP_DATA_DIR
       встроенного проекта нет; путь не абсолютный — старт падает; папку не создать — встроенного проекта нет,
       причина — в логе. Контракт образа: /opt/builtin (опись, только чтение) и /app-data (пустая, 65532:65532)
WHY    встроенный проект с учебными картами и картой по умолчанию «Как работать со stit-core» (BE-33): карты кладёт
       бэкенд, они в образе
ACTION на компьютере — bind папки внутри папки установки (владелец — человек, 0750) в /app-data и APP_DATA_DIR=/app-data
       в environment api; make up создаёт её, как папку проектов; doctor — проверка записи в неё. На сервере —
       именованный том app-data в /app-data: пустой том берёт владельца 65532 из образа
WHO    проект (stit-core-app/infra: compose установки, doctor, README)
DECIDE —
RISK   без тома при корне только для чтения или с папкой не того владельца встроенного проекта нет, в логе — отказ
       записи; без тома при корне на запись правки учебных карт пропадают с пересозданием контейнера
===

=== INFRA HANDOFF · stit-core-app/backend ===
WHAT   API: встроенных проектов два — stit-core и «Сеть клиник» (org clinic), листинг проектов ставит их первыми по
       порядку описи; listMaps проекта заказчика отдаёт только его карты: карточки-ссылки на карту по умолчанию
       больше нет, поле link снято из контракта (openapi.json); default — у «Как работать» проекта stit-core.
       Папки встроенных проектов — APP_DATA_DIR/projects/stit-core/ и APP_DATA_DIR/projects/clinic/
WHY    кабинет сам открывает «Как работать» проекта stit-core, у проектов заказчиков — только их карты
ACTION выкатывать вместе с кабинетом, который не читает link; инфре — ничего: том app-data тот же
WHO    проект (stit-core-app/frontend — кабинет)
DECIDE —
RISK   кабинет, который ждёт link, на новом бэкенде не покажет «Как работать» в перечне карт проекта заказчика
===

=== INFRA HANDOFF · stit-core-app/backend ===
WHAT   API: правка со старого вида ложится столкновением — editMap с expected_version меньше версии журнала, чьи
       места после неё меняли, отвечает 200 со state «столкновение», карта не меняется, элементы заняты до
       разбора; 409 EXCHANGE_STALE_VERSION снят, expected_version больше версии журнала — 409
       EXCHANGE_VERSION_AHEAD. Новая операция decideMapChange (POST /api/projects/{id}/maps/{map}/changes/{n}/
       decision): confirm или reject столкновения. У элементов правки в ответах editMap и decideMapChange и в
       pending getMap — current (место на карте сейчас) и change (правка, что его поставила)
WHY    столкновения правок и их разбор человеком
ACTION выкатывать вместе с кабинетом, который показывает столкновение и разбор; инфре — ничего
WHO    проект (stit-core-app/frontend — кабинет)
DECIDE —
RISK   кабинет без разбора на новом бэкенде покажет правку со старого вида принятой, а карта не изменится;
       элементы столкновения заняты, пока его не разберут
===

=== INFRA HANDOFF · stit-core-app/backend ===
WHAT   образ backend: утилита слоя КПО в /opt/layer-tools — шаблона стратегии v2.6.0, её опись знает схемы тегов
       v2.0.0–v2.6.0: стратегии на них подключаются (POST /api/projects). Карта с подписями веток таблицы решений
       (rows[].label) читается и пишется, в ответе getMap подпись — в content; правка таблицы без подписей их не
       стирает. Вид карты map.view.yaml утилита проверяет, если он есть; схема вида форку не нужна. env, миграции,
       порт, USER, точка входа и проверка здоровья — те же, образ backend-migrate не меняется
WHY    стратегии заказчиков — на шаблоне v2.6.0, а форк подключается, только если его схемы — тегов из описи утилиты
ACTION выкатить новый образ backend; compose, .env и тома установки — без изменений
WHO    проект (stit-core-app/infra: выкатка образа)
DECIDE —
RISK   новые правила утилиты дают картам прежних шаблонов новые предупреждения и подсказки — их видно в находках;
       карта с ошибкой по новым правилам не загрузится, у встроенных карт и примера v2.1.3 ошибок нет
===
