-- name: SaveJournal :one
INSERT INTO journals (project_id, map_ref, source)
VALUES ($1, $2, $3)
ON CONFLICT (project_id, map_ref) DO UPDATE SET source = EXCLUDED.source, updated_at = NOW()
RETURNING id, created_at, updated_at;

-- name: DeleteJournalChanges :exec
DELETE FROM journal_changes WHERE journal_id = $1;

-- name: InsertJournalChange :exec
INSERT INTO journal_changes (journal_id, n, changed_at, author, action, refs, items, state, decided_n, decided_by, decided_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: SetJournalChangeDecided :exec
UPDATE journal_changes
SET state = $3, decided_n = $4, decided_by = $5, decided_at = $6
WHERE journal_id = $1 AND n = $2;

-- name: GetJournal :one
SELECT id, project_id, map_ref, source, created_at, updated_at
FROM journals
WHERE project_id = $1 AND map_ref = $2;

-- name: GetJournalForUpdate :one
SELECT id, project_id, map_ref, source, created_at, updated_at
FROM journals
WHERE project_id = $1 AND map_ref = $2
FOR UPDATE;

-- name: UpdateJournalSource :one
UPDATE journals
SET source = $2, updated_at = NOW()
WHERE id = $1
RETURNING updated_at;

-- name: ListJournalChanges :many
SELECT n, changed_at, author, action, refs, items, state, decided_n, decided_by, decided_at
FROM journal_changes
WHERE journal_id = $1
ORDER BY n;

-- name: InsertJournalRequest :exec
INSERT INTO journal_requests (journal_id, request_id, n, body_hash)
VALUES ($1, $2, $3, $4);

-- name: GetJournalRequest :one
SELECT n, body_hash
FROM journal_requests
WHERE journal_id = $1 AND request_id = $2;

-- name: GetProjectRequest :one
SELECT j.map_ref, r.n, r.body_hash
FROM journal_requests r
JOIN journals j ON j.id = r.journal_id
WHERE j.project_id = $1 AND r.request_id = $2
ORDER BY j.map_ref
LIMIT 1;

-- name: ListJournalHeads :many
SELECT j.map_ref,
       COALESCE(last.n, 0)::integer AS version,
       COALESCE(last.changed_at, '')::text AS last_at,
       COALESCE(last.author, '')::text AS last_by,
       (SELECT COUNT(*) FROM journal_changes p
        WHERE p.journal_id = j.id AND p.state = ANY(sqlc.arg(pending)::text[]))::integer AS pending
FROM journals j
LEFT JOIN LATERAL (
    SELECT c.n, c.changed_at, c.author
    FROM journal_changes c
    WHERE c.journal_id = j.id
    ORDER BY c.n DESC
    LIMIT 1
) last ON TRUE
WHERE j.project_id = $1 AND j.map_ref = ANY(sqlc.arg(map_refs)::text[])
ORDER BY j.map_ref;

-- name: DeleteJournal :exec
DELETE FROM journals WHERE map_ref = $2 AND project_id = $1;
