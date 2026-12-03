package layertool_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

// CheckEdit проверяет снимок, где файлы папки карты — из правки: утилита читает карту правки, а не форка, файл, которого
// в форке нет, ложится в папку карты; форк не меняется, снимка после проверки нет.
func TestCheckEdit(t *testing.T) {
	t.Parallel()
	record := filepath.Join(t.TempDir(), "call.json")
	s := newSandbox(t, fake{Echo: true, Record: record})
	writeFile(t, filepath.Join(s.fork, "docs", "xpm", "clinic", "map.comments.yaml"), "comments\n")
	edited := []layertool.File{
		{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\nmap: {name: Правка}\n")},
		{Name: "docs/xpm/clinic/map.changes.yaml", Data: []byte("context: 1\n")},
	}

	findings, err := s.tool(t).CheckEdit(t.Context(), s.fork, "clinic", edited)

	require.NoError(t, err)
	require.Len(t, findings, 1)
	require.Equal(t, "xpm: 4\nmap: {name: Правка}\n", findings[0].Message, "the utility reads the edited map")
	data, err := os.ReadFile(record)
	require.NoError(t, err)
	var got call
	require.NoError(t, json.Unmarshal(data, &got))
	require.Equal(t, []string{"docs/xpm/clinic/map.changes.yaml", "docs/xpm/clinic/map.comments.yaml", "docs/xpm/clinic/map.yaml"}, got.Files)
	disk, err := os.ReadFile(filepath.Join(s.fork, "docs", "xpm", "clinic", "map.yaml"))
	require.NoError(t, err)
	require.Equal(t, "xpm: 4\n", string(disk), "the fork stays as it is")
	require.Empty(t, s.snapshots(t))
}

// Ошибки утилиты в правке — находки вместе с ErrLayerCheckFailed.
func TestCheckEdit_Findings(t *testing.T) {
	t.Parallel()
	finding := `[{"map": "clinic", "code": "XPM-S03", "severity": "error", "message": "ссылка", "node": "3", "link": null,` +
		` "ref": "xpm:point:clinic/3", "field": null, "file": "map.yaml", "item": null}]`
	s := newSandbox(t, fake{Stdout: finding, Exit: 1})

	findings, err := s.tool(t).CheckEdit(t.Context(), s.fork, "clinic", []layertool.File{{Name: "docs/xpm/clinic/map.yaml", Data: []byte("x")}})

	require.ErrorIs(t, err, layertool.ErrLayerCheckFailed)
	require.Len(t, findings, 1)
	require.Equal(t, "XPM-S03", findings[0].Code)
}

// Файл правки — только файл папки карты под своим путём: чужая папка, путь с «..» или «.», вложенная папка и «файла
// нет» — отказ до утилиты; slug не по образцу и форк вне папки проектов — свои отказы; файл, который снимок не записал,
// — ошибка, и снимка нет.
func TestCheckEdit_Refused(t *testing.T) {
	t.Parallel()
	record := filepath.Join(t.TempDir(), "call.json")
	s := newSandbox(t, fake{Stdout: "[]", Record: record})
	tool := s.tool(t)
	for _, file := range []layertool.File{
		{Name: "docs/xpm/other/map.yaml", Data: []byte("x")},
		{Name: "docs/xpm/clinic/../other/map.yaml", Data: []byte("x")},
		{Name: "docs/xpm/clinic/./map.yaml", Data: []byte("x")},
		{Name: "docs/xpm/clinic/drafts/map.yaml", Data: []byte("x")},
		{Name: "docs/xpm/clinic/map.changes.yaml", Absent: true},
	} {
		_, err := tool.CheckEdit(t.Context(), s.fork, "clinic", []layertool.File{file})
		require.ErrorContains(t, err, "not a file of the map folder", file.Name)
	}
	require.NoFileExists(t, record, "the utility is not called")

	_, err := tool.CheckEdit(t.Context(), s.fork, "Clinic!", nil)
	require.ErrorIs(t, err, layertool.ErrInvalidSlug)
	_, err = tool.CheckEdit(t.Context(), t.TempDir(), "clinic", nil)
	require.ErrorIs(t, err, layertool.ErrOutsideProjects)

	long := "docs/xpm/clinic/" + strings.Repeat("a", 300)
	_, err = tool.CheckEdit(t.Context(), s.fork, "clinic", []layertool.File{{Name: long, Data: []byte("x")}})
	require.ErrorContains(t, err, "layertool: snapshot:")
	require.NoFileExists(t, record)
	require.Empty(t, s.snapshots(t))
}

// Новой карты в форке ещё нет: утилита проверяет её файлы из правки, а папка в форке не заводится.
func TestCheckEdit_NewMap(t *testing.T) {
	t.Parallel()
	record := filepath.Join(t.TempDir(), "call.json")
	s := newSandbox(t, fake{Stdout: "[]", Record: record})

	findings, err := s.tool(t).CheckEdit(t.Context(), s.fork, "novaya", []layertool.File{
		{Name: "docs/xpm/novaya/map.yaml", Data: []byte("xpm: 4\nmap: {name: Новая}\n")},
	})

	require.NoError(t, err)
	require.Empty(t, findings)
	data, err := os.ReadFile(record)
	require.NoError(t, err)
	var got call
	require.NoError(t, json.Unmarshal(data, &got))
	require.Contains(t, got.Files, "docs/xpm/novaya/map.yaml", "the utility reads the map of the edit")
	require.NoDirExists(t, filepath.Join(s.fork, "docs", "xpm", "novaya"))
	require.Empty(t, s.snapshots(t))
}
