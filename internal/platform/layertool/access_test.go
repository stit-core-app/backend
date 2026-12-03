package layertool_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

// Папка карты, куда можно писать, и папка, которой нет, — без отказа: отсутствие видит сверка файлов.
func TestWritable(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})

	require.NoError(t, s.tool(t).Writable(s.fork, "docs/xpm/clinic"))
	require.NoError(t, s.tool(t).Writable(s.fork, "docs/xpm/atlas"))
}

// Папка только для чтения — ErrForkReadOnly; папку не открыть — отказ прав, а не «только для чтения»; форк вне папки
// проектов или его нет — отказы форка.
func TestWritable_Refused(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	folder := filepath.Join(s.fork, "docs", "xpm", "clinic")
	require.NoError(t, os.Chmod(folder, 0o555))
	t.Cleanup(func() { require.NoError(t, os.Chmod(folder, 0o755)) })

	err := s.tool(t).Writable(s.fork, "docs/xpm/clinic")

	require.ErrorIs(t, err, layertool.ErrForkReadOnly)
	require.ErrorIs(t, err, fs.ErrPermission, "the cause stays visible")

	locked := newSandbox(t, fake{})
	dir := filepath.Join(locked.fork, "docs", "xpm", "clinic")
	require.NoError(t, os.Chmod(dir, 0o000))
	t.Cleanup(func() { require.NoError(t, os.Chmod(dir, 0o755)) })
	err = locked.tool(t).Writable(locked.fork, "docs/xpm/clinic")
	require.ErrorIs(t, err, fs.ErrPermission)
	require.NotErrorIs(t, err, layertool.ErrForkReadOnly)

	require.ErrorIs(t, s.tool(t).Writable(t.TempDir(), "docs/xpm/clinic"), layertool.ErrOutsideProjects)
	require.ErrorIs(t, s.tool(t).Writable(filepath.Join(s.projects, "gone"), "docs/xpm/clinic"), fs.ErrNotExist)
}
