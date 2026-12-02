-- 0011_map_folders: папки карт проектов — доступ, отпечатки файлов, записанных или загруженных последними, счётчики
-- записей в базе и отметка загрузки. Отпечаток — имя файла от корня форка и sha256 по тому же номеру; пустой хэш —
-- файла нет.
CREATE TABLE map_folders (
    id               UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id       UUID        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    map_ref          TEXT        NOT NULL,
    access           TEXT        NOT NULL CHECK (access IN ('editable', 'read-only')),
    read_only_reason TEXT        NOT NULL DEFAULT '',
    file_names       TEXT[]      NOT NULL DEFAULT '{}',
    file_hashes      TEXT[]      NOT NULL DEFAULT '{}',
    revision         INT         NOT NULL DEFAULT 0 CHECK (revision >= 0),
    written_revision INT         NOT NULL DEFAULT 0 CHECK (written_revision >= 0 AND written_revision <= revision),
    loaded_by        TEXT,
    loaded_at        TIMESTAMPTZ,
    sync             TEXT        NOT NULL DEFAULT 'ok' CHECK (sync IN ('ok', 'behind', 'changed', 'missing')),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT map_folders_map_key UNIQUE (project_id, map_ref),
    CONSTRAINT map_folders_reason CHECK ((access = 'read-only') = (read_only_reason <> '')),
    CONSTRAINT map_folders_files CHECK (cardinality(file_names) = cardinality(file_hashes)),
    CONSTRAINT map_folders_loaded CHECK ((loaded_by IS NULL) = (loaded_at IS NULL))
);
