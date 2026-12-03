package strategyfork_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/project/infra/strategyfork"
	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

// repo — корень репозитория: учебный форк стратегии и копия утилиты слоя с manifest.json.
var repo = filepath.Join("..", "..", "..", "..", "..")

// projectsDir — папка проектов с копией учебного форка в strategy/.
func projectsDir(t *testing.T) string {
	t.Helper()
	projects := t.TempDir()
	require.NoError(t, os.CopyFS(filepath.Join(projects, "strategy"), os.DirFS(filepath.Join(repo, "test", "fixtures", "strategy"))))
	return projects
}

func newFork(t *testing.T, projects string) project.StrategyFork {
	t.Helper()
	tools, err := filepath.Abs(filepath.Join(repo, "layer-tools"))
	require.NoError(t, err)
	f, err := strategyfork.New(layertool.Config{ProjectsDir: projects, ToolsDir: tools})
	require.NoError(t, err)
	return f
}

// Форк в папке проектов, в том числе по относительной ссылке внутри неё, — путь к нему без ссылок.
func TestInspect_Fork(t *testing.T) {
	t.Parallel()
	projects := projectsDir(t)
	fork := filepath.Join(projects, "strategy")
	link := filepath.Join(projects, "acme")
	require.NoError(t, os.Symlink("strategy", link))
	f := newFork(t, projects)

	for _, path := range []string{fork, link} {
		got, err := f.Inspect(t.Context(), path)
		require.NoError(t, err, path)
		require.Equal(t, fork, got, path)
	}
}

// Каждый отказ форка — свой sentinel домена: вне папки проектов, не форк, формат не тот, нет прав.
func TestInspect_Refused(t *testing.T) {
	t.Parallel()
	projects := projectsDir(t)
	fork := filepath.Join(projects, "strategy")
	schema := filepath.Join(fork, ".claude", "skills", "xpm-deep-dive", "schemas", "map.schema.json")
	edited := filepath.Join(projects, "edited")
	require.NoError(t, os.CopyFS(edited, os.DirFS(fork)))
	require.NoError(t, os.WriteFile(filepath.Join(edited, ".claude", "skills", "xpm-deep-dive", "schemas", "map.schema.json"),
		[]byte(`{"properties":{"xpm":{"const":4}}}`), 0o644))
	linked := filepath.Join(projects, "linked")
	require.NoError(t, os.CopyFS(linked, os.DirFS(fork)))
	linkedSchema := filepath.Join(linked, ".claude", "skills", "xpm-deep-dive", "schemas", "map.schema.json")
	require.NoError(t, os.Remove(linkedSchema))
	require.NoError(t, os.Symlink(schema, linkedSchema))
	empty := filepath.Join(projects, "empty")
	require.NoError(t, os.Mkdir(empty, 0o755))
	file := filepath.Join(projects, "file")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o644))
	locked := filepath.Join(projects, "locked")
	require.NoError(t, os.Mkdir(locked, 0o000))
	t.Cleanup(func() { require.NoError(t, os.Chmod(locked, 0o755)) })
	require.NoError(t, os.Symlink("loop", filepath.Join(projects, "loop")))
	require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(projects, "out")))
	f := newFork(t, projects)

	tests := []struct {
		name string
		path string
		want error
	}{
		{"outside the projects", t.TempDir(), project.ErrOutsideProjects},
		{"the projects themselves", projects, project.ErrOutsideProjects},
		{"no folder", filepath.Join(projects, "missing"), project.ErrStrategyNotFound},
		{"no layer schemas", empty, project.ErrStrategyNotFound},
		{"a file", file, project.ErrStrategyNotFound},
		{"a file in the path", filepath.Join(file, "x"), project.ErrStrategyNotFound},
		{"link loop", filepath.Join(projects, "loop"), project.ErrStrategyNotFound},
		{"link outside", filepath.Join(projects, "out"), project.ErrStrategyNotFound},
		{"edited schema", edited, project.ErrFormatVersionMismatch},
		{"schema is a link", linked, project.ErrFormatVersionMismatch},
		{"no access", locked, project.ErrStrategyUnavailable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := f.Inspect(t.Context(), tc.path)
			require.ErrorIs(t, err, tc.want)
			require.Empty(t, got)
		})
	}
}

// Отмена запроса — сбой, а не отказ форка.
func TestInspect_Canceled(t *testing.T) {
	t.Parallel()
	projects := projectsDir(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := newFork(t, projects).Inspect(ctx, filepath.Join(projects, "strategy"))

	require.ErrorIs(t, err, context.Canceled)
	for _, sentinel := range []error{
		project.ErrOutsideProjects, project.ErrStrategyNotFound, project.ErrFormatVersionMismatch, project.ErrStrategyUnavailable,
	} {
		require.NotErrorIs(t, err, sentinel)
	}
}

// Без папки проектов сервис стартует, а подключить проект нельзя; папка или утилита не годятся — ошибка старта.
func TestNew(t *testing.T) {
	t.Parallel()
	f, err := strategyfork.New(layertool.Config{})
	require.NoError(t, err)
	_, err = f.Inspect(t.Context(), "/projects/acme")
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)

	_, err = strategyfork.New(layertool.Config{ProjectsDir: "projects"})
	require.Error(t, err, "a relative projects directory")
	_, err = strategyfork.New(layertool.Config{ProjectsDir: t.TempDir(), ToolsDir: t.TempDir()})
	require.Error(t, err, "no manifest.json in the tools directory")
}

// Карты форка — по алфавиту; файлы карты — по порядку MapFiles, содержимое как есть, пропавших нет.
func TestMapsAndReadMap(t *testing.T) {
	t.Parallel()
	projects := projectsDir(t)
	fork := filepath.Join(projects, "strategy")
	f := newFork(t, projects)

	slugs, err := f.Maps(t.Context(), fork)
	require.NoError(t, err)
	require.Equal(t, []string{"zapis-k-vrachu"}, slugs)

	files, err := f.ReadMap(t.Context(), fork, "zapis-k-vrachu")
	require.NoError(t, err)
	want, err := os.ReadFile(filepath.Join(fork, "docs", "xpm", "zapis-k-vrachu", "map.yaml"))
	require.NoError(t, err)
	present := map[string]bool{"docs/xpm/zapis-k-vrachu/map.yaml": true, ".claude/skills/entrypoint/state/xpm/zapis-k-vrachu/prep.yaml": true}
	require.Len(t, files, len(project.MapFiles("zapis-k-vrachu")))
	for i, file := range files {
		require.Equal(t, project.MapFiles("zapis-k-vrachu")[i], file.Name)
		require.Equal(t, !present[file.Name], file.Absent, file.Name)
	}
	require.Equal(t, want, files[0].Data)
}

// Файлы папки для показа — по порядку FolderFiles: содержимое и время изменения с диска, у пропавших — ни того ни
// другого.
func TestReadFolder(t *testing.T) {
	t.Parallel()
	projects := projectsDir(t)
	fork := filepath.Join(projects, "strategy")
	at := time.Date(2026, 11, 29, 14, 5, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(filepath.Join(fork, "docs", "xpm", "zapis-k-vrachu", "map.md"), at, at))
	f := newFork(t, projects)

	files, err := f.ReadFolder(t.Context(), fork, "zapis-k-vrachu")

	require.NoError(t, err)
	present := map[string]bool{
		"docs/xpm/zapis-k-vrachu/map.yaml": true, "docs/xpm/zapis-k-vrachu/map.md": true, ".claude/skills/entrypoint/state/xpm/zapis-k-vrachu/prep.yaml": true,
	}
	require.Len(t, files, len(project.FolderFiles("zapis-k-vrachu")))
	for i, file := range files {
		require.Equal(t, project.FolderFiles("zapis-k-vrachu")[i], file.Name)
		require.Equal(t, !present[file.Name], file.Absent, file.Name)
		require.Equal(t, file.Absent, file.ModTime.IsZero(), file.Name)
	}
	want, err := os.ReadFile(filepath.Join(fork, "docs", "xpm", "zapis-k-vrachu", "map.md"))
	require.NoError(t, err)
	require.Equal(t, want, files[1].Data)
	require.True(t, files[1].ModTime.Equal(at), "map.md: %v", files[1].ModTime)
}

// Запись в папку карты открыта, и в папку, которой ещё нет, — тоже: её отсутствие видит сверка; папка только для чтения
// — закрыта; форка нет, он вне папки проектов, папку не открыть или папки проектов нет — недоступна.
func TestWriteAccess(t *testing.T) {
	t.Parallel()
	projects := projectsDir(t)
	fork := filepath.Join(projects, "strategy")
	require.NoError(t, os.MkdirAll(filepath.Join(fork, "docs", "xpm", "locked"), 0o000))
	require.NoError(t, os.MkdirAll(filepath.Join(fork, "docs", "xpm", "shut"), 0o555))
	t.Cleanup(func() {
		require.NoError(t, os.Chmod(filepath.Join(fork, "docs", "xpm", "locked"), 0o755))
		require.NoError(t, os.Chmod(filepath.Join(fork, "docs", "xpm", "shut"), 0o755))
	})
	f := newFork(t, projects)
	ctx := t.Context()

	require.Equal(t, project.FilesWriteOpen, f.WriteAccess(ctx, fork, "zapis-k-vrachu"))
	require.Equal(t, project.FilesWriteOpen, f.WriteAccess(ctx, fork, "atlas"), "no map folder yet")
	require.Equal(t, project.FilesWriteClosed, f.WriteAccess(ctx, fork, "shut"))
	require.Equal(t, project.FilesWriteUnavailable, f.WriteAccess(ctx, fork, "locked"))
	require.Equal(t, project.FilesWriteUnavailable, f.WriteAccess(ctx, filepath.Join(projects, "missing"), "zapis-k-vrachu"))
	require.Equal(t, project.FilesWriteUnavailable, f.WriteAccess(ctx, t.TempDir(), "zapis-k-vrachu"))
	none, err := strategyfork.New(layertool.Config{})
	require.NoError(t, err)
	require.Equal(t, project.FilesWriteUnavailable, none.WriteAccess(ctx, fork, "zapis-k-vrachu"))
}

// Отказы чтения файлов форка — свои sentinel домена; без папки проектов — «недоступна».
func TestMapsAndReadMap_Refused(t *testing.T) {
	t.Parallel()
	projects := projectsDir(t)
	fork := filepath.Join(projects, "strategy")
	link := filepath.Join(fork, "docs", "xpm", "zapis-k-vrachu", "map.comments.yaml")
	require.NoError(t, os.Symlink(filepath.Join(fork, "docs", "xpm", "zapis-k-vrachu", "map.yaml"), link))
	other := filepath.Join(fork, "docs", "xpm", "other")
	require.NoError(t, os.Mkdir(other, 0o755))
	require.NoError(t, os.Symlink(filepath.Join(fork, "docs", "xpm", "zapis-k-vrachu", "map.yaml"), filepath.Join(other, "map.yaml")))
	locked := filepath.Join(projects, "locked")
	require.NoError(t, os.Mkdir(locked, 0o000))
	t.Cleanup(func() { require.NoError(t, os.Chmod(locked, 0o755)) })
	f := newFork(t, projects)

	tests := []struct {
		name string
		path string
		want error
	}{
		{"outside the projects", t.TempDir(), project.ErrOutsideProjects},
		{"fork gone", filepath.Join(projects, "missing"), project.ErrStrategyNotFound},
		{"map file is a link", fork, project.ErrUnreadableMapFile},
		{"no access", locked, project.ErrStrategyUnavailable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := f.ReadMap(t.Context(), tc.path, "zapis-k-vrachu")
			require.ErrorIs(t, err, tc.want)
			_, err = f.Maps(t.Context(), tc.path)
			require.ErrorIs(t, err, tc.want)
			folder, err := f.ReadFolder(t.Context(), tc.path, "zapis-k-vrachu")
			if errors.Is(tc.want, project.ErrUnreadableMapFile) {
				require.NoError(t, err, "a file that is not read stays in the folder")
				require.True(t, folder[2].Unreadable, folder[2].Name)
				require.False(t, folder[0].Unreadable)
				return
			}
			require.ErrorIs(t, err, tc.want)
		})
	}

	none, err := strategyfork.New(layertool.Config{})
	require.NoError(t, err)
	_, err = none.Maps(t.Context(), fork)
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
	_, err = none.ReadMap(t.Context(), fork, "zapis-k-vrachu")
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
	_, err = none.ReadFolder(t.Context(), fork, "zapis-k-vrachu")
	require.ErrorIs(t, err, project.ErrStrategyUnavailable)
}

// Папка слоя — файл: отказ «файл карты не читается», а не сбой.
func TestMaps_LayerIsAFile(t *testing.T) {
	t.Parallel()
	projects := projectsDir(t)
	plain := filepath.Join(projects, "plain")
	require.NoError(t, os.MkdirAll(filepath.Join(plain, "docs"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(plain, "docs", "xpm"), []byte("x"), 0o644))

	_, err := newFork(t, projects).Maps(t.Context(), plain)

	require.ErrorIs(t, err, project.ErrUnreadableMapFile)
}
