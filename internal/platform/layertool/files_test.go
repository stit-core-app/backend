package layertool_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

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

// Stamped — файлы, как у Files, и время изменения того же чтения; у файла, которого нет, времени нет.
func TestStamped(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	at := time.Date(2026, 11, 29, 14, 5, 0, 0, time.UTC)
	layer := filepath.Join(s.fork, "docs", "xpm", "clinic", "map.yaml")
	require.NoError(t, os.Chtimes(layer, at, at))
	symlink(t, layer, filepath.Join(s.fork, "docs", "xpm", "clinic", "link.yaml"))
	names := []string{"docs/xpm/clinic/link.yaml", "docs/xpm/clinic/map.yaml", "docs/xpm/clinic/map.marks.yaml"}

	files, err := s.tool(t).Stamped(s.fork, names)

	require.NoError(t, err, "a file that is not read does not stop the others")
	require.ErrorIs(t, files[0].Err, layertool.ErrForkFile)
	require.Equal(t, []layertool.Stamped{
		{File: layertool.File{Name: names[0]}, Err: files[0].Err},
		{File: layertool.File{Name: names[1], Data: []byte("xpm: 4\n")}, ModTime: files[1].ModTime},
		{File: layertool.File{Name: names[2], Absent: true}},
	}, files)
	require.True(t, files[1].ModTime.Equal(at), "the time of the file, not of the read: %v", files[1].ModTime)
	_, err = s.tool(t).Stamped(t.TempDir(), names)
	require.ErrorIs(t, err, layertool.ErrOutsideProjects)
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

// Папка слоя — файл, ссылка наружу, петля ссылок или FIFO: файл форка негоден, и FIFO не держит перечень.
func TestMaps_BadLayerFolder(t *testing.T) {
	t.Parallel()
	for name, arrange := range map[string]func(t *testing.T, s sandbox){
		"docs is a file":    func(t *testing.T, s sandbox) { writeFile(t, filepath.Join(s.fork, "docs"), "x\n") },
		"docs link outside": func(t *testing.T, s sandbox) { symlink(t, t.TempDir(), filepath.Join(s.fork, "docs")) },
		"docs link loop":    func(t *testing.T, s sandbox) { symlink(t, "docs", filepath.Join(s.fork, "docs")) },
		"layer is a fifo": func(t *testing.T, s sandbox) {
			require.NoError(t, syscall.Mkfifo(filepath.Join(s.fork, "docs", "xpm"), 0o644))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSandbox(t, fake{})
			require.NoError(t, os.RemoveAll(filepath.Join(s.fork, "docs")))
			if name == "layer is a fifo" {
				require.NoError(t, os.Mkdir(filepath.Join(s.fork, "docs"), 0o755))
			}
			arrange(t, s)
			tool := s.tool(t)
			done := make(chan error, 2)
			go func() {
				_, err := tool.Maps(s.fork)
				done <- err
				_, _, err = tool.Check(t.Context(), s.fork, "clinic", nil)
				done <- err
			}()
			for range 2 {
				select {
				case err := <-done:
					require.ErrorIs(t, err, layertool.ErrForkFile)
				case <-time.After(10 * time.Second):
					t.Fatal("reading the layer folder hangs")
				}
			}
		})
	}
}

// Папка карты длиннее предела slug — не карта; ровно в предел — карта.
func TestMaps_LongSlug(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	limit, long := strings.Repeat("b", 100), strings.Repeat("a", 101)
	writeFile(t, filepath.Join(s.fork, "docs", "xpm", limit, "map.yaml"), "xpm: 4\n")
	writeFile(t, filepath.Join(s.fork, "docs", "xpm", long, "map.yaml"), "xpm: 4\n")
	tool := s.tool(t)

	slugs, err := tool.Maps(s.fork)

	require.NoError(t, err)
	require.Equal(t, []string{limit, "clinic"}, slugs)
	_, _, err = tool.Check(t.Context(), s.fork, long, nil)
	require.ErrorIs(t, err, layertool.ErrInvalidSlug)
}
