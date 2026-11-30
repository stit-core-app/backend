---
id: stack.config
kind: config
name: config
status: draft
---

# Config — конфигурация и секреты

Этот артефакт — материализованная таблица всех env (тип, default, sensitive) и
release-checklist. Конфиг = app-сторона (`internal/platform/config`: структура `App`, `config.Load`) +
golibinfra-сторона (envconfig-теги kit-структур, `<kit>.NewConfig`). Новый `envconfig:"..."` дописывается сюда тем же PR.

## Required env
<Без них приложение не стартует (fail-fast при сборке графа). Таблица `| Env | Тип | Назначение | Где живёт |`. Эти переменные едут в INFRA-HANDOFF.>

## Optional env
<С code-default в kit-структурах; переопределяй только когда дефолт не подходит. Группируй по префиксу подсекциями `### <Группа>` с таблицей `| Env | Default | Назначение |` по подключённым китам (напр. Postgres `PG_*`, HTTP `HTTP_*`, Auth `JWT_*`/`ARGON2_*`, Log `LOG_*`).>

## Secrets
<Sensitive env (JWT/OIDC-ключи, DB-пароль в `PG_DSN`, ...): таблица `| Env | Тип | Назначение |`. Факт «нужен» и тип — НЕ значение; кто выдаёт (проектная инфра). Прокатка значений — зона infra-репо (инжектятся в окружение контейнера), не здесь.>

## Validation
<Как валидируется конфиг на старте (fail-fast): обязательность, формат, диапазоны; что не пускает вне `APP_ENV=dev` `config.Guard` по группе проверок `config.ProvideUnsafe` (cookie без Secure, логи без маскирования, docs, токены без aud и ключ подписи из примеров) и dev-only адаптеры (лог-mailer). Добавь подсекцию `### Release-checklist` — перед релизом сверять: новые `envconfig` дописаны в таблицы выше, Sensitive-ключи проброшены проектной инфрой в окружение контейнера.>

## Generates
<Что de-template родит:
- `internal/platform/config` (структуры + загрузка)
- `.env.example` (required+optional с дефолтами)
- seed для INFRA-HANDOFF (required env + секреты)>
