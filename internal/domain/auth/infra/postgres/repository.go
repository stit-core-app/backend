package postgres

import (
	"context"
	"fmt"

	"git.stit.tech/stit-core-app/backend/internal/domain/auth"
	"git.stit.tech/stit-core-app/backend/internal/domain/auth/infra/postgres/db"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

type agentSessions struct {
	q *db.Queries
}

func NewAgentSessions(database *pgkit.DB) auth.AgentSessions {
	return &agentSessions{q: db.New(database)}
}

// Insert: ID сессии выдаёт кит, а не клиент, — чужой формат и сессия, которой нет, — ошибка.
func (r *agentSessions) Insert(ctx context.Context, sessionID string) error {
	id, err := pgkit.ParseUUID(sessionID)
	if err != nil {
		return fmt.Errorf("auth repo: insert agent session: %w", err)
	}
	if err := r.q.InsertAgentSession(ctx, id); err != nil {
		return fmt.Errorf("auth repo: insert agent session: %w", err)
	}
	return nil
}

func (r *agentSessions) Exists(ctx context.Context, sessionID string) (bool, error) {
	id, err := pgkit.ParseUUID(sessionID)
	if err != nil {
		return false, fmt.Errorf("auth repo: agent session exists: %w", err)
	}
	exists, err := r.q.AgentSessionExists(ctx, id)
	if err != nil {
		return false, fmt.Errorf("auth repo: agent session exists: %w", err)
	}
	return exists, nil
}
