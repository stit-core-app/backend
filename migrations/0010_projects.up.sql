-- 0010_projects: проекты заказчиков — форки стратегии в папке проектов этого устройства.
-- Организация форка — ключ проекта на любом устройстве, путь к форку — один проект на форк.
CREATE TABLE projects (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    org        TEXT        NOT NULL,
    name       TEXT        NOT NULL,
    strategy   TEXT        NOT NULL,
    state      TEXT        NOT NULL DEFAULT 'active' CHECK (state IN ('active', 'archived')),
    origin     TEXT        NOT NULL DEFAULT 'connected' CHECK (origin IN ('connected', 'builtin')),
    version    INT         NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT projects_org_key UNIQUE (org),
    CONSTRAINT projects_strategy_key UNIQUE (strategy)
);
