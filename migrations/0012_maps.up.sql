-- 0012_maps: карты КПО проектов — снимок файла map.yaml как есть, имя и статус из паспорта и порядок списков файла.
CREATE TABLE maps (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id      UUID        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    map_ref         TEXT        NOT NULL,
    name            TEXT        NOT NULL,
    status          TEXT        NOT NULL CHECK (status IN ('draft', 'stable')),
    source          BYTEA       NOT NULL,
    stages_order    TEXT[]      NOT NULL,
    channels_order  TEXT[]      NOT NULL,
    nodes_order     TEXT[]      NOT NULL,
    zones_order     TEXT[]      NOT NULL,
    corridors_order TEXT[]      NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT maps_map_key UNIQUE (project_id, map_ref)
);
