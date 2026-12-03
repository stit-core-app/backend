-- name: InsertProject :one
INSERT INTO projects (org, name, strategy, state, origin, description)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, version, created_at, updated_at;

-- name: GetProjectByID :one
SELECT id, org, name, strategy, state, origin, version, created_at, updated_at, description
FROM projects
WHERE id = $1;

-- name: GetProjectByOrg :one
SELECT id, org, name, strategy, state, origin, version, created_at, updated_at, description
FROM projects
WHERE org = $1;

-- name: UpdateProject :one
UPDATE projects
SET strategy = $3, description = $4, state = $5, version = version + 1, updated_at = NOW()
WHERE id = $1 AND version = $2
RETURNING version, updated_at;

-- name: ListProjects :many
SELECT id, org, name, strategy, state, origin, version, created_at, updated_at, description
FROM projects
WHERE sqlc.narg(state)::text IS NULL OR state = sqlc.narg(state)::text
-- Встроенные — по порядку описи образа. Имена — в порядке русского алфавита при любой локали базы: ё рядом с е,
-- латиница — после кириллицы.
ORDER BY origin = 'builtin' DESC, array_position(sqlc.arg(builtin)::text[], org), name COLLATE "ru-x-icu", org
LIMIT sqlc.arg(page_size)
OFFSET sqlc.arg(page_offset);

-- name: CountProjectStates :one
SELECT COUNT(*) FILTER (WHERE state = 'active') AS active, COUNT(*) FILTER (WHERE state = 'archived') AS archived
FROM projects;
