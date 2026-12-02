package layertool_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

// Fork — путь к форку без ссылок: прямой путь и относительная ссылка внутри папки проектов дают одну папку, в том числе
// через папку проектов, заданную ссылкой.
func TestFork(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	symlink(t, "strategy", filepath.Join(s.projects, "acme"))
	configured := filepath.Join(t.TempDir(), "projects")
	symlink(t, s.projects, configured)
	s.cfg.ProjectsDir = configured
	tool := s.tool(t)

	for _, path := range []string{s.fork, filepath.Join(s.projects, "acme"), filepath.Join(configured, "strategy")} {
		got, err := tool.Fork(path)
		require.NoError(t, err, path)
		require.Equal(t, s.fork, got, path)
	}
}

// Путь вне папки проектов отказ получает по строке, есть он или нет; внутри неё нет пути, не папка, петля ссылок и
// ссылка наружу — форка нет; нет прав — как есть.
func TestFork_Refused(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	writeFile(t, filepath.Join(s.projects, "file"), "x\n")
	symlink(t, "loop", filepath.Join(s.projects, "loop"))
	symlink(t, t.TempDir(), filepath.Join(s.projects, "out"))
	locked := filepath.Join(s.projects, "locked")
	require.NoError(t, os.Mkdir(locked, 0o000))
	t.Cleanup(func() { require.NoError(t, os.Chmod(locked, 0o755)) })
	tool := s.tool(t)

	for _, tc := range []struct {
		name, path string
		err        error
	}{
		{"outside, existing", t.TempDir(), layertool.ErrOutsideProjects},
		{"outside, missing", filepath.Join(t.TempDir(), "missing"), layertool.ErrOutsideProjects},
		{"the projects themselves", s.projects, layertool.ErrOutsideProjects},
		{"sibling with the same prefix", s.projects + "-other", layertool.ErrOutsideProjects},
		{"missing", filepath.Join(s.projects, "missing"), fs.ErrNotExist},
		{"a file", filepath.Join(s.projects, "file"), fs.ErrNotExist},
		{"a file in the path", filepath.Join(s.projects, "file", "x"), fs.ErrNotExist},
		{"link loop", filepath.Join(s.projects, "loop"), fs.ErrNotExist},
		{"link outside", filepath.Join(s.projects, "out"), fs.ErrNotExist},
		{"no access", locked, fs.ErrPermission},
	} {
		got, err := tool.Fork(tc.path)
		require.ErrorIs(t, err, tc.err, tc.name)
		require.Empty(t, got, tc.name)
	}
}

// Папку проектов, заданную ссылкой, перенаправили после старта: путь через ссылку уводит из папки, которую открыл
// сервис, — отказ.
func TestFork_ProjectsRedirected(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	configured := filepath.Join(t.TempDir(), "projects")
	symlink(t, s.projects, configured)
	s.cfg.ProjectsDir = configured
	tool := s.tool(t)
	other := t.TempDir()
	require.NoError(t, os.Remove(configured))
	symlink(t, other, configured)

	_, err := tool.Fork(filepath.Join(configured, "strategy"))
	require.ErrorIs(t, err, fs.ErrNotExist, "no fork at the new place")

	require.NoError(t, os.Mkdir(filepath.Join(other, "strategy"), 0o755))
	_, err = tool.Fork(filepath.Join(configured, "strategy"))
	require.ErrorIs(t, err, layertool.ErrOutsideProjects, "a fork at the new place")
}
