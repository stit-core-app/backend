package authgate

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core/golibinfra/authnkit"
	"git.stit.tech/stit-core/golibinfra/httpkit"
)

type Extractor struct {
	parser authnkit.JWTParser
}

func NewExtractor(parser authnkit.JWTParser) *Extractor {
	return &Extractor{parser: parser}
}

func (e *Extractor) Extract(r *http.Request) (context.Context, error) {
	token, err := tokenFromRequest(r)
	if err != nil {
		return r.Context(), err
	}

	claims, err := e.parser.ParseAccess(r.Context(), token)
	if err != nil {
		return r.Context(), SessionErrors.Map(fmt.Errorf("authgate: parse jwt: %w", err))
	}

	sub, _ := claims["sub"].(string)
	role, _ := claims["role"].(string)
	agent, _ := claims["agent"].(bool)

	id := identity.Identity{
		UserID: sub,
		Role:   identity.Role(role),
		Agent:  agent,
	}
	// Субъект httpkit — личность запроса для идемпотентности: без него запрос не дедуплицируется.
	return httpkit.ContextWithSubject(identity.With(r.Context(), id), sub), nil
}

func tokenFromRequest(r *http.Request) (string, error) {
	c, err := r.Cookie(CookieAccess)
	if err != nil || c.Value == "" {
		return "", errors.New("authgate: no auth cookie")
	}
	return c.Value, nil
}
