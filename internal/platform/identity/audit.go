package identity

import (
	"context"
	"maps"

	"git.stit.tech/stit-core/golibinfra/auditkit"
)

// AgentAudit — аудит, в котором запись запроса сессии агента несёт метку (metadata.agent): правки агента отличаются от
// правок человека в любом домене, и писать метку домену не нужно.
func AgentAudit(next auditkit.Logger) auditkit.Logger {
	return agentAudit{next: next}
}

type agentAudit struct {
	next auditkit.Logger
}

func (a agentAudit) Log(ctx context.Context, e auditkit.Entry) error {
	if id, ok := From(ctx); ok && id.Agent {
		// Metadata — map вызывающего: метку получает копия.
		e.Metadata = maps.Clone(e.Metadata)
		if e.Metadata == nil {
			e.Metadata = map[string]any{}
		}
		e.Metadata["agent"] = true
	}
	return a.next.Log(ctx, e)
}
