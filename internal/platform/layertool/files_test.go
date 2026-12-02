package layertool_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

// Files — файлы по порядку путей: содержимое или отметка, что файла нет.
func TestFiles(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	writeFile(t, filepath.Join(s.fork, "docs", "xpm", "clinic", "map.comments.yaml"), "context: 1\n")
	names := []string{"docs/xpm/clinic/map.yaml", "docs/xpm/clinic/map.marks.yaml", "docs/xpm/clinic/map.comments.yaml"}

	files, err := s.tool(t).Files(s.fork, names)

	require.NoError(t, err)
	require.Equal(t, []layertool.File{
		{Name: names[0], Data: []byte("xpm: 4\n")},
		{Name: names[1], Absent: true},
		{Name: names[2], Data: []byte("context: 1\n")},
	}, files)
}

// Ссылку, папку и файл сверх предела Files не читает; форк вне папки проектов — отказ.
func TestFiles_Refused(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	writeFile(t, filepath.Join(s.fork, "docs", "xpm", "clinic", "big.yaml"), "0123456789")
	symlink(t, filepath.Join(s.fork, "docs", "xpm", "clinic", "map.yaml"), filepath.Join(s.fork, "docs", "xpm", "clinic", "link.yaml"))
	s.cfg.MaxFile = 9
	tool := s.tool(t)

	for _, name := range []string{"docs/xpm/clinic/big.yaml", "docs/xpm/clinic/link.yaml", "docs/xpm/clinic"} {
		files, err := tool.Files(s.fork, []string{"docs/xpm/clinic/map.yaml", name})
		require.ErrorIs(t, err, layertool.ErrForkFile, name)
		require.Nil(t, files, name)
	}
	_, err := tool.Files(t.TempDir(), []string{"docs/xpm/clinic/map.yaml"})
	require.ErrorIs(t, err, layertool.ErrOutsideProjects)
}

// Карты — папки docs/xpm с map.yaml по алфавиту: папка без карты, не slug, ссылка и файл — не карты.
func TestMaps(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	xpm := filepath.Join(s.fork, "docs", "xpm")
	writeFile(t, filepath.Join(xpm, "a-map", "map.yaml"), "xpm: 4\n")
	writeFile(t, filepath.Join(xpm, "empty", "notes.md"), "notes\n")
	writeFile(t, filepath.Join(xpm, "Not_Slug", "map.yaml"), "xpm: 4\n")
	writeFile(t, filepath.Join(xpm, "README.md"), "readme\n")
	symlink(t, filepath.Join(xpm, "a-map"), filepath.Join(xpm, "linked"))

	slugs, err := s.tool(t).Maps(s.fork)

	require.NoError(t, err)
	require.Equal(t, []string{"a-map", "clinic"}, slugs)
}

// Форк без docs/xpm — пустой перечень, а не ошибка.
func TestMaps_NoLayer(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	bare := filepath.Join(s.projects, "bare")
	writeSchemas(t, bare, false)

	slugs, err := s.tool(t).Maps(bare)

	require.NoError(t, err)
	require.Equal(t, []string{}, slugs)
}

// map.yaml — ссылка: отказ ErrForkFile; папка карты или слоя не читается и форк вне папки проектов — ошибка.
func TestMaps_Refused(t *testing.T) {
	t.Parallel()
	link := newSandbox(t, fake{})
	symlink(t, filepath.Join(link.fork, "docs", "xpm", "clinic", "map.yaml"), filepath.Join(link.fork, "docs", "xpm", "other", "map.yaml"))
	_, err := link.tool(t).Maps(link.fork)
	require.ErrorIs(t, err, layertool.ErrForkFile)

	for _, dir := range []string{filepath.Join("docs", "xpm", "clinic"), filepath.Join("docs", "xpm")} {
		s := newSandbox(t, fake{})
		locked := filepath.Join(s.fork, dir)
		require.NoError(t, os.Chmod(locked, 0o000))
		t.Cleanup(func() { require.NoError(t, os.Chmod(locked, 0o755)) })

		_, err := s.tool(t).Maps(s.fork)

		require.ErrorIs(t, err, fs.ErrPermission, dir)
		require.NotErrorIs(t, err, layertool.ErrForkFile, dir)
	}

	_, err = link.tool(t).Maps(t.TempDir())
	require.ErrorIs(t, err, layertool.ErrOutsideProjects)
}
