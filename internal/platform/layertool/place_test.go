package layertool_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

// Путь строго внутри папки проектов — как её задали или с раскрытыми ссылками; сама папка и соседняя — нет.
func TestContains(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	link := filepath.Join(t.TempDir(), "projects")
	symlink(t, s.projects, link)
	s.cfg.ProjectsDir = link
	tool := s.tool(t)

	resolved, err := filepath.EvalSymlinks(s.fork)
	require.NoError(t, err)
	require.True(t, tool.Contains(filepath.Join(link, "strategy")))
	require.True(t, tool.Contains(resolved))
	require.False(t, tool.Contains(link))
	require.False(t, tool.Contains(link+"-other/strategy"))
}

// Схемы форматов — файлы копии утилиты по их путям в форке, по ключу формата: context, xpm, xpm-prep.
func TestSchemas(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	for _, p := range schemaPaths {
		data, err := os.ReadFile(filepath.Join("..", "..", "..", "layer-tools", p.copy))
		require.NoError(t, err)
		writeFile(t, filepath.Join(s.tools, filepath.FromSlash(p.copy)), string(data))
	}

	got, err := s.tool(t).Schemas()

	require.NoError(t, err)
	names := make([]string, len(got))
	for i, f := range got {
		names[i] = f.Name
		want, err := os.ReadFile(filepath.Join(s.fork, filepath.FromSlash(f.Name)))
		require.NoError(t, err)
		require.Equal(t, string(want), string(f.Data), f.Name)
	}
	require.Equal(t, []string{schemaPaths[2].fork, schemaPaths[0].fork, schemaPaths[1].fork}, names)
}

// Схемы нет в копии утилиты или путь первой схемы (context) в форке не под .claude/skills/ — отказ.
func TestSchemas_Refused(t *testing.T) {
	t.Parallel()
	t.Run("no schema in the copy", func(t *testing.T) {
		t.Parallel()
		_, err := newSandbox(t, fake{}).tool(t).Schemas()
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
	for _, schema := range []string{"docs/map.schema.json", ".claude/skills/../../map.schema.json"} {
		t.Run(schema, func(t *testing.T) {
			t.Parallel()
			s := newSandbox(t, fake{})
			manifest := strings.Replace(string(realManifest(t)), schemaPaths[2].fork, schema, 1)
			writeFile(t, filepath.Join(s.tools, "manifest.json"), manifest)
			_, err := s.tool(t).Schemas()
			require.ErrorContains(t, err, "is not under .claude/skills/")
		})
	}
}

// Папки создаются вместе с родителями, лежащие остаются; путь не чистый, вне форка или занятый файлом — отказ, а
// остальные папки создаются.
func TestMakeDirs(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	tool := s.tool(t)
	writeFile(t, filepath.Join(s.fork, "docs", "file"), "x")

	require.NoError(t, tool.MakeDirs(s.fork, []string{"docs/xpm/new/deep", "docs/xpm/clinic"}))
	info, err := os.Stat(filepath.Join(s.fork, "docs", "xpm", "new", "deep"))
	require.NoError(t, err)
	require.True(t, info.IsDir())

	err = tool.MakeDirs(s.fork, []string{"docs/./x", "docs/file/x", "docs/made"})
	require.ErrorContains(t, err, "docs/./x: not a folder of the fork")
	require.ErrorIs(t, err, layertool.ErrForkFile)
	_, statErr := os.Stat(filepath.Join(s.fork, "docs", "made"))
	require.NoError(t, statErr)

	require.ErrorIs(t, tool.MakeDirs(filepath.Join(t.TempDir(), "x"), []string{"docs"}), layertool.ErrOutsideProjects)
}
