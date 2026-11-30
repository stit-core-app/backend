package authgate

import (
	"errors"
	"net/http"

	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/httpkit"
)

// ForbiddenRule — отказ policy → 403 FORBIDDEN: общее правило таблицы ошибок каждого домена.
var ForbiddenRule = httpkit.ErrorRule{Match: isForbidden, Status: http.StatusForbidden, Code: "FORBIDDEN", Detail: "Для этого действия не хватает прав. Если оно вам нужно, обратитесь к администратору системы."}

func isForbidden(err error) bool {
	var fe *policy.ForbiddenError
	return errors.As(err, &fe)
}
