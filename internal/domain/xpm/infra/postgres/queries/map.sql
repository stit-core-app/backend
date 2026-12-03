-- name: SaveMap :one
INSERT INTO maps (project_id, map_ref, name, status, source, stages_order, channels_order, nodes_order, zones_order,
                  corridors_order)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (project_id, map_ref) DO UPDATE
SET name = EXCLUDED.name, status = EXCLUDED.status, source = EXCLUDED.source, stages_order = EXCLUDED.stages_order,
    channels_order = EXCLUDED.channels_order, nodes_order = EXCLUDED.nodes_order, zones_order = EXCLUDED.zones_order,
    corridors_order = EXCLUDED.corridors_order, updated_at = NOW()
RETURNING id, created_at, updated_at;

-- name: GetMap :one
SELECT id, project_id, map_ref, name, status, source, stages_order, channels_order, nodes_order, zones_order,
       corridors_order, created_at, updated_at
FROM maps
WHERE project_id = $1 AND map_ref = $2;

-- name: ListMapHeads :many
SELECT map_ref, name, status, source
FROM maps
WHERE project_id = $1 AND map_ref = ANY(sqlc.arg(map_refs)::text[])
ORDER BY map_ref;

-- name: DeleteMap :exec
DELETE FROM maps WHERE map_ref = $2 AND project_id = $1;
