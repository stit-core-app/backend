# Handoff

=== INFRA HANDOFF · stit-core-app/backend ===
WHAT   env сервиса backend (docs/stack/config.md, .env.example). Required: APP_ENV, PG_DSN (секрет), JWT_SECRET
       (секрет, от 32 байт), HTTP_CORS_ORIGINS, NATS_JETSTREAM_ENABLED=true, NATS_JS_STREAM_NAMES=user,verification,
       AUDIT_RETENTION_DAYS=30, OTEL_SDK_DISABLED=true (или OTEL_SERVICE_NAME), вне dev — JWT_AUDIENCE=backend.
       Optional с решённым значением: HTTP_TRUST_PROXY_HOPS=1 (дефолт 0), OUTBOX_RETENTION_MONTHS=0 (дефолт).
       cmd/seed-admin: SEED_ADMIN_EMAIL и SEED_ADMIN_PASSWORD (секрет) — required, SEED_ADMIN_NAME — дефолт Admin
WHY    платформа развёрнута по стеку (/de-template, A.3): контракт env сервиса — .env.example
ACTION сверить environment сервиса backend в compose установки и её .env с этим списком: PG_DSN (пароль базы) и
       JWT_SECRET — в .env, остальное — в compose; SEED_ADMIN_PASSWORD — только окружением запуска seed-admin
WHO    проект (stit-core-app/infra: compose env / .env)
DECIDE дефолты остальных переменных (Optional env в docs/stack/config.md) ок?
RISK   без required-переменной сервис не стартует; без HTTP_TRUST_PROXY_HOPS=1 за Traefik все клиенты делят один
       лимит входа и антибрутфорс по адресу прокси; стрим verification и PASSWORD_RESET_MAIL_PAUSE уходят шагом S7
       плана onboarding — отдельным блоком
===
