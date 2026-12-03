-- name: DeleteMapThreads :exec
DELETE FROM comment_threads WHERE project_id = $1 AND map_ref = $2;

-- name: InsertThread :one
INSERT INTO comment_threads (
    project_id, map_ref, n, ref, field, state, resolved_by, resolved_at, posts, deleted_by, deleted_at, version
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING id, created_at, updated_at;

-- name: ListMapThreads :many
SELECT id, n, ref, field, state, resolved_by, resolved_at, posts, deleted_by, deleted_at, version, created_at, updated_at
FROM comment_threads
WHERE project_id = $1 AND map_ref = $2
ORDER BY n;

-- name: UpdateThread :one
UPDATE comment_threads
SET state = $3, resolved_by = $4, resolved_at = $5, posts = $6, deleted_by = $7, deleted_at = $8,
    version = version + 1, updated_at = NOW()
WHERE id = $1 AND version = $2
RETURNING version, updated_at;

-- name: InsertCommentRequest :exec
INSERT INTO comment_requests (thread_id, project_id, map_ref, request_id, post_n, body_hash)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: GetCommentRequest :one
SELECT thread_id, post_n, body_hash
FROM comment_requests
WHERE project_id = $1 AND map_ref = $2 AND request_id = $3;
