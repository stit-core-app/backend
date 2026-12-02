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
