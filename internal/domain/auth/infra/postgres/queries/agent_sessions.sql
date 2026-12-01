-- name: InsertAgentSession :exec
INSERT INTO agent_sessions (session_id)
VALUES ($1);

-- name: AgentSessionExists :one
SELECT EXISTS (
    SELECT 1
    FROM agent_sessions
    WHERE session_id = $1
);
