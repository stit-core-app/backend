package xpm_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
)

func TestNewMap(t *testing.T) {
	t.Parallel()
	source := []byte("xpm: 4\n")
	m, err := xpm.NewMap("p1", "clinic", sample(), source)

	require.NoError(t, err)
	require.Equal(t, &xpm.Map{
		ProjectID: "p1", Slug: "clinic", Name: "Запись к врачу", Status: "draft", Source: source, Order: sample().Order(),
	}, m)
	require.Equal(t, "xpm:map:clinic", m.Ref())
	source[0] = 'X'
	require.Equal(t, byte('x'), m.Source[0], "the map keeps its own copy of the file")
}

func TestNewMap_Refused(t *testing.T) {
	t.Parallel()
	for _, slug := range []string{"", "Clinic", "clinic/", "..", strings.Repeat("a", 101)} {
		_, err := xpm.NewMap("p1", slug, sample(), nil)
		require.ErrorIs(t, err, xpm.ErrInvalidMap, "slug %q", slug)
	}
	_, err := xpm.NewMap("p1", strings.Repeat("a", 100), sample(), nil)
	require.NoError(t, err, "slug at the limit")

	broken := sample()
	broken.Links[0].To = "9"
	_, err = xpm.NewMap("p1", "clinic", broken, nil)
	require.ErrorIs(t, err, xpm.ErrBrokenReference)
}
