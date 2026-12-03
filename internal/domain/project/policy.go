package project

import (
	"context"

	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

// Пределы полей проекта; их же держит maxLength полей в delivery/http. Путь — в байтах: он ключ уникального индекса, а
// ключ btree не длиннее трети страницы Postgres (около 2,7 КБ).
const (
	maxOrgLen  = 64
	maxNameLen = 200
	// maxDescriptionLen — описание проекта в знаках: строка под именем в перечне проектов; длины атрибута — 10/60/160.
	maxDescriptionLen = 160
	maxStrategyLen    = 1024
	maxSlugLen        = 100
)

type Policy struct{}

func NewPolicy() Authorizer { return &Policy{} }

// Проекты подключает и видит только админ — единственный пользователь приложения.
func (p *Policy) CanConnectProject(_ context.Context, caller identity.Identity) policy.Decision {
	return adminOnly(caller)
}

func (p *Policy) CanListProjects(_ context.Context, caller identity.Identity) policy.Decision {
	return adminOnly(caller)
}

func (p *Policy) CanChangeProjectState(_ context.Context, caller identity.Identity) policy.Decision {
	return adminOnly(caller)
}

func adminOnly(caller identity.Identity) policy.Decision {
	if caller.Role == identity.RoleAdmin {
		return policy.Allow()
	}
	return policy.Deny("admin only")
}
