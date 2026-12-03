-- 0017_comment_threads: ветки комментариев карт — номер в карте, адрес элемента и поле, состояние, кто решил и записи по
-- порядку. Удалённая ветка остаётся с отметкой, чтобы вернуть её отменой. Время — строкой, как в файле: timestamptz
-- потерял бы пояс записи. Ключ запроса — у ветки, которую он начал или дописал, и уходит вместе с ней.
CREATE TABLE comment_threads (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id  UUID        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    map_ref     TEXT        NOT NULL,
    n           INT         NOT NULL CHECK (n >= 1),
    ref         TEXT        NOT NULL,
    field       TEXT        NOT NULL DEFAULT '',
    state       TEXT        NOT NULL CHECK (state IN ('открыт', 'решён')),
    resolved_by TEXT,
    resolved_at TEXT,
    posts       JSONB       NOT NULL CHECK (jsonb_typeof(posts) = 'array' AND jsonb_array_length(posts) >= 1),
    deleted_by  TEXT,
    deleted_at  TEXT,
    version     INT         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT comment_threads_n_key UNIQUE (project_id, map_ref, n),
    CONSTRAINT comment_threads_resolved CHECK (
        (resolved_by IS NULL) = (resolved_at IS NULL) AND (resolved_by IS NOT NULL) = (state = 'решён')
    ),
    CONSTRAINT comment_threads_deleted CHECK ((deleted_by IS NULL) = (deleted_at IS NULL))
);

CREATE TABLE comment_requests (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    thread_id  UUID NOT NULL REFERENCES comment_threads (id) ON DELETE CASCADE,
    project_id UUID NOT NULL,
    map_ref    TEXT NOT NULL,
    request_id UUID NOT NULL,
    post_n     INT  NOT NULL CHECK (post_n >= 1),
    body_hash  TEXT NOT NULL,
    CONSTRAINT comment_requests_key UNIQUE (project_id, map_ref, request_id)
);
