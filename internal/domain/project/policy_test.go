package project_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
)

func TestPolicy(t *testing.T) {
	t.Parallel()
	p := project.NewPolicy()
	tests := []struct {
		name   string
		caller identity.Identity
		want   bool
	}{
		{"admin", identity.Identity{UserID: "a1", Role: identity.RoleAdmin}, true},
		{"client", identity.Identity{UserID: "u1", Role: identity.RoleClient}, false},
		{"no role", identity.Identity{UserID: "u1"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, p.CanConnectProject(context.Background(), tc.caller).IsAllowed)
			require.Equal(t, tc.want, p.CanListProjects(context.Background(), tc.caller).IsAllowed)
			require.Equal(t, tc.want, p.CanChangeProjectState(context.Background(), tc.caller).IsAllowed)
		})
	}
}
