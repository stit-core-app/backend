package http

import "git.stit.tech/stit-core-app/backend/pkg/paging"

type ProjectConnectInput struct {
	Body struct {
		Org      string `json:"org"      maxLength:"64"   minLength:"1" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$" required:"true"`
		Name     string `json:"name"     maxLength:"200"  minLength:"1" required:"true"`
		Strategy string `json:"strategy" maxLength:"4096" minLength:"1" required:"true"`
	}
}

type ProjectConnectOutput struct {
	Body struct {
		Data ProjectView `json:"data"`
	}
}

type ProjectListInput struct {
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
