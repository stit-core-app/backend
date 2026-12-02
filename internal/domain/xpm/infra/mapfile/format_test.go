package mapfile_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/mapfile"
)

// examples — карта клиники и примеры утилиты слоя: эталоны круга — testdata/format/<имя>.yaml.
func examples() map[string]string {
	root := filepath.Join("..", "..", "..", "..", "..", "layer-tools", "xpm-deep-dive")
	out := map[string]string{"clinic": filepath.Join(root, "examples", "clinic", "map.yaml")}
	for _, name := range []string{"clean", "clean-detail", "clean-to-be", "seeded"} {
		out[name] = filepath.Join(root, "scripts", "fixtures", name, "map.yaml")
	}
	return out
}

// Пример в виде писателя — его эталон: те же данные, ключи по схеме; эталон пишется сам собой байт в байт.
func TestFormat_Golden(t *testing.T) {
	t.Parallel()
	for name, path := range examples() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src, err := os.ReadFile(path)
			require.NoError(t, err)
			golden, err := os.ReadFile(filepath.Join("testdata", "format", name+".yaml"))
			require.NoError(t, err)

			got, err := mapfile.New().Format(src)

			require.NoError(t, err)
			require.Equal(t, string(golden), string(got))
			again, err := mapfile.New().Format(got)
			require.NoError(t, err)
			require.Equal(t, string(got), string(again), "the written map is written the same")
			var before, after any
			require.NoError(t, yaml.Unmarshal(src, &before))
			require.NoError(t, yaml.Unmarshal(got, &after))
			require.Equal(t, before, after, "the data of the map stays")
		})
	}
}

// Скаляр в поле-строке — строкой; карта не по схеме — ошибки разбора; карта, которой не уместиться в предел текста
// писателя, — ErrInvalidMap.
func TestFormat_Edges(t *testing.T) {
	t.Parallel()
	codec := mapfile.New()

	got, err := codec.Format([]byte(strings.Replace(base, `- id: "1"`, "- id: 1", 1)))
	require.NoError(t, err)
	require.Contains(t, string(got), `- id: "1"`)

	_, err = codec.Format([]byte("xpm: 4\nmap: {name: x, colour: red}\n"))
	require.ErrorIs(t, err, xpm.ErrInvalidMap)
	_, err = codec.Format([]byte("xpm: 3\nmap: {name: x}\n"))
	require.ErrorIs(t, err, xpm.ErrFormatVersionMismatch)

	var b strings.Builder
	b.WriteString("    in:\n      - &o {text: \"" + strings.Repeat("я", 8<<10) + "\", nature: данные}\n")
	for range 2000 {
		b.WriteString("      - *o\n")
	}
	_, err = codec.Format([]byte(strings.Replace(base, "    in:\n      - Желание попасть к врачу\n", b.String(), 1)))
	require.ErrorIs(t, err, xpm.ErrInvalidMap)
}
