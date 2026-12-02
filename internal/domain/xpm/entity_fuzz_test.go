package xpm_test

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
)

var fuzzSlug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Карта принята, только когда имя папки — slug утилиты не длиннее предела; адрес карты — xpm:map:<slug>.
func FuzzNewMap(f *testing.F) {
	f.Add("clinic")
	f.Add("")
	f.Add("../etc")
	f.Fuzz(func(t *testing.T, slug string) {
		m, err := xpm.NewMap("p1", slug, sample(), nil)
		if len(slug) > 100 || !fuzzSlug.MatchString(slug) {
			require.ErrorIs(t, err, xpm.ErrInvalidMap, "slug %q", slug)
			return
		}
		require.NoError(t, err)
		require.Equal(t, "xpm:map:"+slug, m.Ref())
	})
}
