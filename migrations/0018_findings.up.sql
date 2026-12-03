-- 0018_findings: находки карт — находки смыслового аудита и решения по машинным находкам утилиты слоя, как в файле
-- map.findings.yaml, по порядку файла; in_file = false — метка «Нужна правка» у машинной, только в базе. Прогоны
-- аудита по лучам и итог проверки карты утилитой — только в базе. Время прогона и решения — строкой, как в файле:
-- timestamptz потерял бы пояс записи.
CREATE TABLE findings (
    id          UUID    PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id  UUID    NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    map_ref     TEXT    NOT NULL,
    seq         INT     NOT NULL CHECK (seq >= 1),
    code        TEXT    NOT NULL,
    ref         TEXT    NOT NULL,
    field       TEXT    NOT NULL DEFAULT '',
    audit       TEXT    NOT NULL,
    lens        TEXT    NOT NULL,
    severity    TEXT    NOT NULL CHECK (severity IN ('ошибка', 'предупреждение', 'подсказка')),
    title       TEXT    NOT NULL,
    risk        TEXT    NOT NULL,
    suggestion  TEXT    NOT NULL,
    evidence    TEXT    NOT NULL,
    found_at    TEXT    NOT NULL,
    state       TEXT    NOT NULL CHECK (state IN ('открыта', 'править', 'принята', 'ложная')),
    decided_by  TEXT,
    decided_at  TEXT,
    decided_why TEXT,
    in_file     BOOLEAN NOT NULL DEFAULT TRUE,
    CONSTRAINT findings_key UNIQUE (project_id, map_ref, code, ref, field),
    CONSTRAINT findings_seq_key UNIQUE (project_id, map_ref, seq),
    CONSTRAINT findings_decided CHECK (
        (decided_by IS NULL) = (decided_at IS NULL)
        AND (decided_by IS NULL) = (state = 'открыта')
        AND (state NOT IN ('принята', 'ложная') OR decided_why IS NOT NULL)
    ),
    CONSTRAINT findings_in_file CHECK (in_file OR state = 'править')
);

CREATE TABLE finding_runs (
    project_id UUID NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    map_ref    TEXT NOT NULL,
    audit      TEXT NOT NULL,
    lens       TEXT NOT NULL,
    run_at     TEXT NOT NULL,
    CONSTRAINT finding_runs_pkey PRIMARY KEY (project_id, map_ref, audit, lens)
);

CREATE TABLE map_checks (
    project_id UUID        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    map_ref    TEXT        NOT NULL,
    revision   INT         NOT NULL CHECK (revision >= 0),
    items      JSONB       NOT NULL DEFAULT '[]'::jsonb,
    checked_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT map_checks_pkey PRIMARY KEY (project_id, map_ref)
);
