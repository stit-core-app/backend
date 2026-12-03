-- name: DeleteMapThreads :exec
DELETE FROM comment_threads WHERE project_id = $1 AND map_ref = $2;

-- name: InsertThread :exec
INSERT INTO comment_threads (
    project_id, map_ref, n, ref, field, state, resolved_by, resolved_at, posts, deleted_by, deleted_at, version
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: ListMapThreads :many
SELECT id, n, ref, field, state, resolved_by, resolved_at, posts, deleted_by, deleted_at, version, created_at, updated_at
FROM comment_threads
WHERE project_id = $1 AND map_ref = $2
ORDER BY n;
