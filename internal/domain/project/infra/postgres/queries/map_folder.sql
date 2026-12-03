-- name: InsertMapFolder :one
INSERT INTO map_folders (project_id, map_ref, access, read_only_reason, file_names, file_hashes, sync)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, created_at, updated_at;

-- name: GetMapFolderForUpdate :one
SELECT id, project_id, map_ref, access, read_only_reason, file_names, file_hashes, revision, written_revision,
       loaded_by, loaded_at, sync, created_at, updated_at, written_at
FROM map_folders
WHERE project_id = $1 AND map_ref = $2
FOR UPDATE;

-- name: UpdateMapFolder :one
UPDATE map_folders
SET file_names = $2, file_hashes = $3, revision = $4, written_revision = $5, loaded_by = $6, loaded_at = $7,
    sync = $8, written_at = $9, updated_at = NOW()
WHERE id = $1
RETURNING updated_at;

-- name: ListMapFolders :many
SELECT id, project_id, map_ref, access, read_only_reason, file_names, file_hashes, revision, written_revision,
       loaded_by, loaded_at, sync, created_at, updated_at, written_at
FROM map_folders
WHERE project_id = $1
ORDER BY map_ref;

-- name: ListAllMapFolders :many
SELECT id, project_id, map_ref, access, read_only_reason, file_names, file_hashes, revision, written_revision,
       loaded_by, loaded_at, sync, created_at, updated_at, written_at
FROM map_folders
ORDER BY project_id, map_ref;

-- name: ListBehindMapFolders :many
SELECT id, project_id, map_ref, access, read_only_reason, file_names, file_hashes, revision, written_revision,
       loaded_by, loaded_at, sync, created_at, updated_at, written_at
FROM map_folders
WHERE sync = 'behind'
ORDER BY project_id, map_ref;

-- name: DeleteMapFolder :exec
DELETE FROM map_folders WHERE map_ref = $2 AND project_id = $1;
