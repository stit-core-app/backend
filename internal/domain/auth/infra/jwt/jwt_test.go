package jwt_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/auth"
	authjwt "git.stit.tech/stit-core-app/backend/internal/domain/auth/infra/jwt"
	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core/golibinfra/authnkit"
)

// Роль claim'а — роль учётной записи: по ней authgate собирает личность, а policy решает права.
func TestTokens_AccessCarriesRole(t *testing.T) {
	t.Parallel()
	j, err := authnkit.NewHS256JWT(authnkit.JWTConfig{Secret: strings.Repeat("s", authnkit.MinSecretLen), AccessTTL: 15 * time.Minute})
	require.NoError(t, err)
	for _, tc := range []struct {
		role identity.Role
		want string
	}{
		{identity.RoleClient, "client"},
		{identity.RoleAdmin, "admin"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			t.Parallel()
			token, err := authjwt.NewTokens(j).IssueAccess(context.Background(), &auth.User{ID: "u1", Role: tc.role}, false)
			require.NoError(t, err)

			claims, err := j.ParseAccess(context.Background(), token)
			require.NoError(t, err)
			require.Equal(t, "u1", claims["sub"])
			require.Equal(t, tc.want, claims["role"])
		})
	}
}

// Метка входа агента — claim agent: он есть только у токена входа агента, токен без него — вход человека.
func TestTokens_AgentMark(t *testing.T) {
	t.Parallel()
	j, err := authnkit.NewHS256JWT(authnkit.JWTConfig{Secret: strings.Repeat("s", authnkit.MinSecretLen), AccessTTL: 15 * time.Minute})
	require.NoError(t, err)
	claims := func(t *testing.T, agent bool) map[string]any {
		t.Helper()
		token, err := authjwt.NewTokens(j).IssueAccess(context.Background(), &auth.User{ID: "u1", Role: identity.RoleClient}, agent)
		require.NoError(t, err)
		got, err := j.ParseAccess(context.Background(), token)
		require.NoError(t, err)
		return got
	}

	t.Run("agent login", func(t *testing.T) {
		t.Parallel()
		got := claims(t, true)
		require.Equal(t, true, got["agent"])
		require.Equal(t, "u1", got["sub"])
		require.Equal(t, "client", got["role"])
	})
	t.Run("human login", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, claims(t, false), "agent")
	})
}
