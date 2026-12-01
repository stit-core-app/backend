package identity_test

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core/golibinfra/auditkit"
	"git.stit.tech/stit-core/golibinfra/testkit/audittest"
)

// Запись запроса сессии агента несёт метку, запись человека и работы без личности — нет; Metadata вызывающего метка не
// меняет.
func TestAgentAudit(t *testing.T) {
	t.Parallel()
	agent := identity.With(context.Background(), identity.Identity{UserID: "u1", Role: identity.RoleAdmin, Agent: true})
	human := identity.With(context.Background(), identity.Identity{UserID: "u1", Role: identity.RoleAdmin})

	cases := []struct {
		name     string
		ctx      context.Context
		metadata map[string]any
		want     map[string]any
	}{
		{name: "agent session", ctx: agent, want: map[string]any{"agent": true}},
		{name: "agent session keeps the metadata", ctx: agent, metadata: map[string]any{"reason": "edit"}, want: map[string]any{"reason": "edit", "agent": true}},
		{name: "human session", ctx: human, metadata: map[string]any{"reason": "edit"}, want: map[string]any{"reason": "edit"}},
		{name: "no identity", ctx: context.Background()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := &audittest.Recorder{}
			metadata := maps.Clone(tc.metadata)

			require.NoError(t, identity.AgentAudit(rec).Log(tc.ctx, auditkit.Entry{Action: "update", Resource: "user", Metadata: metadata}))
			require.Equal(t, tc.want, rec.Last("update").Metadata)
			require.Equal(t, tc.metadata, metadata, "the metadata of the caller stays as it was")
		})
	}
}

func TestAgentAudit_LogError(t *testing.T) {
	t.Parallel()
	errAudit := errors.New("audit_log: connection refused")
	ctx := identity.With(context.Background(), identity.Identity{UserID: "u1", Agent: true})

	err := identity.AgentAudit(&audittest.Recorder{LogErr: errAudit}).Log(ctx, auditkit.Entry{Action: "update", Resource: "user"})
	require.ErrorIs(t, err, errAudit)
}
