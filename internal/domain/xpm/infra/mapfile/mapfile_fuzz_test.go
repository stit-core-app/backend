package mapfile_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/mapfile"
)

// Разбор любых байт не падает: ошибка — ErrInvalidMap или ErrFormatVersionMismatch, а разобранная карта — с
// паспортом, узлами известного вида и тем же итогом при повторе.
func FuzzParse(f *testing.F) {
	clinic, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "test", "fixtures", "strategy", "docs", "xpm", "zapis-k-vrachu", "map.yaml"))
	require.NoError(f, err)
	for _, seed := range [][]byte{[]byte(base), clinic, nil, []byte("xpm: 5\nmap: {name: a, status: draft}\n"), []byte("- [")} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		doc, err := mapfile.New().Parse(data)
		if err != nil {
			require.True(t, errors.Is(err, xpm.ErrInvalidMap) || errors.Is(err, xpm.ErrFormatVersionMismatch), "%v", err)
			return
		}
		for _, n := range doc.Nodes {
			if slices.Contains([]string{"point", "trigger", "event"}, n.Type) {
				continue
			}
			require.ErrorIs(t, doc.Validate(), xpm.ErrInvalidMap, "node type %q", n.Type)
		}
		again, err := mapfile.New().Parse(data)
		require.NoError(t, err)
		require.Equal(t, doc, again)
	})
}
