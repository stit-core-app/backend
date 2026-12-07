---
id: stack.observability
kind: observability
name: observability
status: stable
---

# Observability — логирование

Сервис эмитит структурные логи в stdout через `golibinfra/logkit`; сбор и хранение — зона установки (log-driver
Docker). Коллектор OTLP — решение хаба. Телеметрия включена по умолчанию, и без `OTEL_SERVICE_NAME` сервис с ней не
стартует. Поэтому на установке без коллектора обязательна `OTEL_SDK_DISABLED=true`: метрики и трейсы не уходят,
trace-context соседей идёт дальше как пришёл. Бизнес-метрики доменов (`biz_*`, `metrics.go`) — только под алерт.

## Log sink
Structured slog → stdout (`docker compose logs backend`). `LOG_FORMAT=json` и `LOG_LEVEL=info` — дефолты кита;
`LOG_SILENT` по умолчанию выключен. Маскирование логов включено, `LOG_REDACT_DISABLED` вне dev не пускает `config.Guard`.
`trace_id`/`span_id` в записи — только у работы с доверенным входящим trace-context; сквозной идентификатор
запроса — `request_id`.

## Log levels & content
Как в скелете: `info` — старт (`starting` с `component`/`version`/`commit`) и работа доменов, `error` — сбои
usecase и зависимостей; security-значимые операции — в журнале аудита (auditkit). Логи — только через
`logkit.Logger`, без токенов, паролей и персональных данных.

## Generates
- logkit-wiring: logger в fx-графе, stdout-sink, формат и уровень из `LOG_*` — как в скелете.
- старт-лог `starting` с `component`/`version`/`commit` (ldflags из `docs/stack/service.md`) — как в скелете.
