package exchange

import (
	"context"

	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

type Policy struct{}

func NewPolicy() Authorizer { return &Policy{} }

// Карты проекта читает только админ.
func (p *Policy) CanReadMaps(_ context.Context, caller identity.Identity) policy.Decision {
	return adminOnly(caller)
}

// Карты из файлов загружает только админ — единственный пользователь приложения: человек или агент.
func (p *Policy) CanLoadProject(_ context.Context, caller identity.Identity) policy.Decision {
	return adminOnly(caller)
}

// Карту правит только админ.
func (p *Policy) CanEditMap(_ context.Context, caller identity.Identity) policy.Decision {
	return adminOnly(caller)
}

func adminOnly(caller identity.Identity) policy.Decision {
	if caller.Role == identity.RoleAdmin {
		return policy.Allow()
	}
	return policy.Deny("admin only")
}
