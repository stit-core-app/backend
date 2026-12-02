-- name: SaveJournal :one
INSERT INTO journals (project_id, map_ref, source)
VALUES ($1, $2, $3)
ON CONFLICT (project_id, map_ref) DO UPDATE SET source = EXCLUDED.source, updated_at = NOW()
RETURNING id, created_at, updated_at;

-- name: DeleteJournalChanges :exec
DELETE FROM journal_changes WHERE journal_id = $1;

-- name: InsertJournalChange :exec
INSERT INTO journal_changes (journal_id, n, changed_at, author, action, refs, state, decided_n, decided_by, decided_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: GetJournal :one
SELECT id, project_id, map_ref, source, created_at, updated_at
FROM journals
WHERE project_id = $1 AND map_ref = $2;

-- name: ListJournalChanges :many
SELECT n, changed_at, author, action, refs, state, decided_n, decided_by, decided_at
FROM journal_changes
WHERE journal_id = $1
ORDER BY n;
