// White-box (package http): таблицы ошибок неэкспортируемые.
package http

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/httpkit"
)

// OpenAPI операции объявляет ошибки, которые отдаёт её usecase (список — по коду usecase). Что ни одна ошибка домена
// не уходит 500, держит таблица projectErrors и archtest TestDomainErrorTables.
func TestErrorMaps(t *testing.T) {
	t.Parallel()
	forbidden := &policy.ForbiddenError{Reason: "test"}
	tests := []struct {
		op   string
		m    httpkit.ErrorMap
		errs []error
	}{
		{"connectProject", connectProjectErrors, []error{
			project.ErrInvalidOrg, project.ErrInvalidName, project.ErrInvalidDescription, project.ErrInvalidStrategy, project.ErrOutsideProjects,
			project.ErrStrategyNotFound, project.ErrFormatVersionMismatch, project.ErrStrategyUnavailable,
			project.ErrStrategyTaken, project.ErrConcurrentUpdate, project.ErrBuiltInProject, forbidden,
		}},
		{"listProjects", listProjectsErrors, []error{forbidden}},
		{"changeProjectState", changeProjectStateErrors, []error{
			project.ErrNotFound, project.ErrBuiltInArchive, project.ErrConcurrentUpdate, forbidden,
		}},
	}
	for _, tc := range tests {
		t.Run(tc.op, func(t *testing.T) {
			t.Parallel()
			require.Empty(t, tc.m.Unmapped(tc.errs...))
		})
	}
}
