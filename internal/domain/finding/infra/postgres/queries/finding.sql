-- name: ListFindings :many
SELECT code, ref, field, audit, lens, severity, title, risk, suggestion, evidence, found_at, state, decided_by,
       decided_at, decided_why, in_file
FROM findings
WHERE project_id = $1 AND map_ref = $2
ORDER BY in_file DESC, seq;

-- name: ListFindingRuns :many
SELECT audit, lens, run_at
FROM finding_runs
WHERE project_id = $1 AND map_ref = $2
ORDER BY audit, lens;

-- name: DeleteFindings :exec
DELETE FROM findings WHERE project_id = $1 AND map_ref = $2;

-- name: InsertFinding :exec
INSERT INTO findings (project_id, map_ref, seq, code, ref, field, audit, lens, severity, title, risk, suggestion, evidence,
                      found_at, state, decided_by, decided_at, decided_why, in_file)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19);

-- name: UpdateFinding :execrows
UPDATE findings
SET state = $6, decided_by = $7, decided_at = $8, decided_why = $9, in_file = $10
WHERE project_id = $1 AND map_ref = $2 AND code = $3 AND ref = $4 AND field = $5;

-- name: DeleteFinding :exec
DELETE FROM findings WHERE project_id = $1 AND map_ref = $2 AND code = $3 AND ref = $4 AND field = $5;

-- name: PutFindingRun :exec
INSERT INTO finding_runs (project_id, map_ref, audit, lens, run_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (project_id, map_ref, audit, lens) DO UPDATE SET run_at = EXCLUDED.run_at;

-- name: DeleteFindingRuns :exec
DELETE FROM finding_runs WHERE project_id = $1 AND map_ref = $2;

-- name: FindingsTouched :one
SELECT EXISTS (SELECT 1 FROM findings f WHERE f.project_id = $1 AND f.map_ref = $2)
    OR EXISTS (SELECT 1 FROM finding_runs r WHERE r.project_id = $1 AND r.map_ref = $2);

-- name: NextFindingSeq :one
SELECT (COALESCE(MAX(seq), 0) + 1)::int AS seq FROM findings WHERE project_id = $1 AND map_ref = $2;

-- name: GetMapCheck :one
SELECT revision, items, checked_at FROM map_checks WHERE project_id = $1 AND map_ref = $2;

-- name: PutMapCheck :execrows
INSERT INTO map_checks (project_id, map_ref, revision, items, checked_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (project_id, map_ref) DO UPDATE
SET revision = EXCLUDED.revision, items = EXCLUDED.items, checked_at = EXCLUDED.checked_at
WHERE map_checks.revision < EXCLUDED.revision;

-- name: DeleteMapCheck :exec
DELETE FROM map_checks WHERE project_id = $1 AND map_ref = $2;
