package project_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
)

func TestNewProject(t *testing.T) {
	t.Parallel()
	const org, name, strategy = "acme", "Акме", "/projects/acme/strategy"
	tests := []struct {
		name            string
		org, cust, path string
		wantErr         error
	}{
		{"plain", org, name, strategy, nil},
		{"org with digits and dashes", "acme-2-lab", name, strategy, nil},
		{"org at the limit", strings.Repeat("a", 64), name, strategy, nil},
		{"name at the limit", org, strings.Repeat("я", 200), strategy, nil},
		{"path at the limit", org, name, "/" + strings.Repeat("a", 4095), nil},
		{"org over the limit", strings.Repeat("a", 65), name, strategy, project.ErrInvalidOrg},
		{"empty org", "", name, strategy, project.ErrInvalidOrg},
		{"org in capitals", "Acme", name, strategy, project.ErrInvalidOrg},
		{"org with a trailing dash", "acme-", name, strategy, project.ErrInvalidOrg},
		{"org with an underscore", "acme_lab", name, strategy, project.ErrInvalidOrg},
		{"empty name", org, "", strategy, project.ErrInvalidName},
		{"blank name", org, "  ", strategy, project.ErrInvalidName},
		{"name over the limit", org, strings.Repeat("я", 201), strategy, project.ErrInvalidName},
		{"NUL in the name", org, "a\x00b", strategy, project.ErrInvalidName},
		{"relative path", org, name, "projects/acme", project.ErrInvalidStrategy},
		{"empty path", org, name, "", project.ErrInvalidStrategy},
		{"path with ..", org, name, "/projects/../etc", project.ErrInvalidStrategy},
		{"path with a trailing slash", org, name, "/projects/acme/", project.ErrInvalidStrategy},
		{"path with a double slash", org, name, "/projects//acme", project.ErrInvalidStrategy},
		{"path with .", org, name, "/projects/./acme", project.ErrInvalidStrategy},
		{"path over the limit", org, name, "/" + strings.Repeat("a", 4096), project.ErrInvalidStrategy},
		{"NUL in the path", org, name, "/projects/a\x00b", project.ErrInvalidStrategy},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := project.NewProject(tc.org, tc.cust, tc.path)
			require.ErrorIs(t, err, tc.wantErr)
			if tc.wantErr == nil {
				require.Equal(t, &project.Project{
					Org: tc.org, Name: tc.cust, Strategy: tc.path, State: project.StateActive, Origin: project.OriginConnected,
				}, got)
			}
		})
	}
}
