-- 0013_journals: журналы правок карт КПО — файл map.changes.yaml как есть и его правки по номерам. Время правки и
-- разбора — строкой, как в файле: timestamptz потерял бы пояс записи. Значения элементов правки — в снимке файла.
CREATE TABLE journals (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    map_ref    TEXT        NOT NULL,
    source     BYTEA,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT journals_map_key UNIQUE (project_id, map_ref)
);

CREATE TABLE journal_changes (
    id         UUID   PRIMARY KEY DEFAULT gen_random_uuid(),
    journal_id UUID   NOT NULL REFERENCES journals (id) ON DELETE CASCADE,
    n          INT    NOT NULL CHECK (n >= 1),
    changed_at TEXT   NOT NULL,
    author     TEXT   NOT NULL,
    action     TEXT   NOT NULL,
    refs       TEXT[] NOT NULL CHECK (cardinality(refs) >= 1),
    state      TEXT   CHECK (state IN ('допущение', 'столкновение', 'подтверждено', 'отклонено')),
    decided_n  INT,
    decided_by TEXT,
    decided_at TEXT,
    CONSTRAINT journal_changes_n_key UNIQUE (journal_id, n),
    CONSTRAINT journal_changes_decided CHECK (
        (decided_n IS NULL) = (decided_by IS NULL)
        AND (decided_n IS NULL) = (decided_at IS NULL)
        AND (decided_n IS NOT NULL) = (state IS NOT NULL AND state IN ('подтверждено', 'отклонено'))
    )
);
