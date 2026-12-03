package http

import (
	"time"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
)

type ProjectView struct {
	ID          string             `json:"id"                    format:"uuid"`
	Org         string             `json:"org"`
	Name        string             `json:"name"`
	Strategy    string             `json:"strategy"`
	State       string             `json:"state"                 enum:"active,archived"`
	Origin      string             `json:"origin"                enum:"connected,builtin"`
	Version     int                `json:"version"`
	CreatedAt   time.Time          `json:"created_at"`
	UpdatedAt   time.Time          `json:"updated_at"`
	Description *string            `json:"description,omitempty" doc:"Описание проекта: у встроенного — из описи образа, у подключённого — от агента при подключении; нет — поля нет"`
	Maps        int                `json:"maps"                  doc:"Сколько карт в работе"`
	Pending     int                `json:"pending"               doc:"Неразобранные правки агента по всем картам проекта"`
	LastChange  *ProjectChangeView `json:"last_change,omitempty" doc:"Последняя правка по картам проекта; правок нет — поля нет"`
}

// ProjectChangeView — последняя правка по картам проекта.
type ProjectChangeView struct {
	At string `json:"at" doc:"Когда — строкой, как в файле правок карты"`
}

// FromCard — карточка перечня: проект, описание, карты в работе, неразобранные правки и последняя правка.
func (v *ProjectView) FromCard(c *project.ProjectCard) {
	v.FromEntity(c.Project)
	v.Maps, v.Pending = c.Maps, c.Pending
	if c.Description != "" {
		v.Description = &c.Description
	}
	if c.LastChangeAt != "" {
		v.LastChange = &ProjectChangeView{At: c.LastChangeAt}
	}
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
