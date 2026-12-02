-- name: InsertProject :one
INSERT INTO projects (org, name, strategy, state, origin)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, version, created_at, updated_at;

-- name: GetProjectByID :one
SELECT id, org, name, strategy, state, origin, version, created_at, updated_at
FROM projects
WHERE id = $1;

-- name: GetProjectByOrg :one
SELECT id, org, name, strategy, state, origin, version, created_at, updated_at
FROM projects
WHERE org = $1;

-- name: UpdateProjectStrategy :one
UPDATE projects
SET strategy = $3, version = version + 1, updated_at = NOW()
WHERE id = $1 AND version = $2
RETURNING version, updated_at;

-- name: ListProjects :many
SELECT id, org, name, strategy, state, origin, version, created_at, updated_at
FROM projects
-- Имена — в порядке русского алфавита при любой локали базы: ё рядом с е, латиница — после кириллицы.
ORDER BY origin = 'builtin' DESC, name COLLATE "ru-x-icu", org
LIMIT $1
OFFSET $2;

-- name: CountProjects :one
SELECT COUNT(*)
FROM projects;
