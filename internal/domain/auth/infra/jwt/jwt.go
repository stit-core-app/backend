// Package jwt — порт Tokens домена auth на HS256-JWT authnkit.
package jwt

import (
	"context"

	"git.stit.tech/stit-core-app/backend/internal/domain/auth"
	"git.stit.tech/stit-core/golibinfra/authnkit"
)

type tokens struct {
	signer authnkit.JWTSigner
}

// NewTokens: TTL, iss, aud и claim typ проставляет кит (SignAccess).
func NewTokens(s authnkit.JWTSigner) auth.Tokens {
	return &tokens{signer: s}
}

// IssueAccess: claim agent есть только у токена входа агента — authgate читает его в личность запроса.
func (t *tokens) IssueAccess(ctx context.Context, u *auth.User, agent bool) (string, error) {
	claims := map[string]any{
		"sub":  u.ID,
		"role": string(u.Role),
	}
	if agent {
		claims["agent"] = true
	}
	return t.signer.SignAccess(ctx, claims)
}
