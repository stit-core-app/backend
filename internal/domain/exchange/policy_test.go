package exchange_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
)

func TestPolicy_CanLoadProject(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		role    identity.Role
		allowed bool
	}{
		{"admin", identity.RoleAdmin, true},
		{"client", identity.RoleClient, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			caller := identity.Identity{UserID: "u1", Role: tc.role}
			require.Equal(t, tc.allowed, exchange.NewPolicy().CanLoadProject(context.Background(), caller).IsAllowed)
			require.Equal(t, tc.allowed, exchange.NewPolicy().CanReadMaps(context.Background(), caller).IsAllowed)
			require.Equal(t, tc.allowed, exchange.NewPolicy().CanEditMap(context.Background(), caller).IsAllowed)
			require.Equal(t, tc.allowed, exchange.NewPolicy().CanOverwriteMap(context.Background(), caller).IsAllowed)
		})
	}
}

// Прогон смыслового аудита шлёт только агент с правами админа: человек и агент без них — отказ.
func TestPolicy_CanSyncFindings(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		caller  identity.Identity
		allowed bool
	}{
		{"agent admin", identity.Identity{UserID: "a1", Role: identity.RoleAdmin, Agent: true}, true},
		{"agent client", identity.Identity{UserID: "a1", Role: identity.RoleClient, Agent: true}, false},
		{"person admin", identity.Identity{UserID: "u1", Role: identity.RoleAdmin}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.allowed, exchange.NewPolicy().CanSyncFindings(context.Background(), tc.caller).IsAllowed)
		})
	}
}
