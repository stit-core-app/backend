package http

import (
	"time"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
)

type ProjectView struct {
	ID        string    `json:"id"         format:"uuid"`
	Org       string    `json:"org"`
	Name      string    `json:"name"`
	Strategy  string    `json:"strategy"`
	State     string    `json:"state"      enum:"active,archived"`
	Origin    string    `json:"origin"     enum:"connected,builtin"`
	Version   int       `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (v *ProjectView) FromEntity(p *project.Project) {
	v.ID = p.ID
	v.Org = p.Org
	v.Name = p.Name
	v.Strategy = p.Strategy
	v.State = string(p.State)
	v.Origin = string(p.Origin)
	v.Version = p.Version
	v.CreatedAt = p.CreatedAt
	v.UpdatedAt = p.UpdatedAt
}
