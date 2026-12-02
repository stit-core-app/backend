package layertool_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

// Сбой утилиты — в ошибке код выхода и последняя строка stderr не длиннее предела, без трассировки: причина идёт в лог.
func TestCheck_UtilityReason(t *testing.T) {
	t.Parallel()
	last := "ValueError " + strings.Repeat("я", 400)
	s := newSandbox(t, fake{Stdout: "[]", Stderr: "Traceback (most recent call last):\n  File \"xpm.py\"\n" + last + "\n", Exit: 2})

	_, files, err := s.tool(t).Check(t.Context(), s.fork, "clinic", nil)

	require.ErrorIs(t, err, layertool.ErrLayerUtilityFailed)
	require.Nil(t, files)
	require.NotContains(t, err.Error(), "Traceback")
	_, reason, ok := strings.Cut(err.Error(), "exit 2: ")
	require.True(t, ok)
	require.True(t, strings.HasPrefix(last, reason), "the head of the last line")
	require.True(t, utf8.ValidString(reason))
	require.Len(t, reason, 299, "300 bytes without the cut letter")
}

// Значения карты в кавычках в причину отказа сборки не попадают: причину пишет лог.
func TestBuild_ReasonWithoutValues(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{Stdout: "не собран: map.yaml не проходит схему\nlanes.0.name: 'Звонок пациенту' is not of type \"integer\"\n", Exit: 1})

	_, err := s.tool(t).Build(t.Context(), s.fork, "clinic", []byte("xpm: 4\n"))

	require.ErrorIs(t, err, layertool.ErrLayerUtilityFailed)
	require.ErrorContains(t, err, "lanes.0.name: '…' is not of type '…'")
	require.NotContains(t, err.Error(), "Звонок")
}
