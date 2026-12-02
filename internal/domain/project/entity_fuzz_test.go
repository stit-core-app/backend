package project_test

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
)

var fuzzOrg = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Проект принят, только когда все три поля годны; иначе — ошибка первого негодного поля по порядку.
func FuzzNewProject(f *testing.F) {
	f.Add("acme", "Акме", "/projects/acme")
	f.Add("", "", "")
	f.Add("acme", "a\x00b", "/projects/../acme")
	f.Fuzz(func(t *testing.T, org, name, strategy string) {
		got, err := project.NewProject(org, name, strategy)
		switch {
		case len(org) > 64 || !fuzzOrg.MatchString(org):
			require.ErrorIs(t, err, project.ErrInvalidOrg, "org %q", org)
		case strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 200 || strings.ContainsRune(name, 0):
			require.ErrorIs(t, err, project.ErrInvalidName, "name %q", name)
		case !strings.HasPrefix(strategy, "/") || filepath.Clean(strategy) != strategy || len(strategy) > 4096 ||
			strings.ContainsRune(strategy, 0):
			require.ErrorIs(t, err, project.ErrInvalidStrategy, "strategy %q", strategy)
		default:
			require.NoError(t, err)
			require.Equal(t, strategy, got.Strategy)
			require.NotContains(t, strings.Split(strategy, "/"), "..")
		}
	})
}
