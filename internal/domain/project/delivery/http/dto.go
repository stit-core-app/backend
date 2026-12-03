package http

import "git.stit.tech/stit-core-app/backend/pkg/paging"

type ProjectConnectInput struct {
	Body struct {
		Org      string `json:"org"      maxLength:"64"   minLength:"1" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$" required:"true"`
		Name     string `json:"name"     maxLength:"200"  minLength:"1" required:"true"`
		Strategy string `json:"strategy" maxLength:"1024" minLength:"1" required:"true"`
		// Description — описание проекта для перечня проектов: что за проект, одной строкой.
		Description string `json:"description,omitempty" doc:"Описание проекта для перечня: что за проект, одной строкой. Новое заменяет прежнее, без него прежнее остаётся" maxLength:"160"`
	}
}

type ProjectConnectOutput struct {
	Body struct {
		Data ProjectView `json:"data"`
	}
}

type ProjectListInput struct {
	Org string `doc:"Организация форка: только её проект" maxLength:"64" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$" query:"org"`
	paging.Page
}

type ProjectListOutput struct {
	Body struct {
		Data  []ProjectView `json:"data"`
		Total int           `json:"total"`
		Page  int           `json:"page"`
		Size  int           `json:"size"`
	}
}
