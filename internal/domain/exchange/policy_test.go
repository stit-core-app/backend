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
