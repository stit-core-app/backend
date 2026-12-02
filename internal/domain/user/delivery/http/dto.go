package http

type UserGetInput struct {
	ID string `path:"id"`
}

type UserGetOutput struct {
	Body struct {
		Data UserView `json:"data"`
	}
}

type UserMeOutput struct {
	Body struct {
		Data UserView `json:"data"`
	}
}

type UserUpdateInput struct {
	ID   string `path:"id"`
	Body struct {
		Name    *string `json:"name,omitempty"   maxLength:"200"       minLength:"1"`
		Status  *string `json:"status,omitempty" enum:"active,blocked"`
		Version int     `json:"version"          required:"true"`
	}
}

type UserUpdateOutput struct {
	Body struct {
		Data UserView `json:"data"`
	}
}
