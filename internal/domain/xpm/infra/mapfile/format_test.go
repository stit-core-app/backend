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

// examples — карты примера клиники и фикстуры утилиты слоя, а карта клиники прежнего шаблона, v2.1.3, — из
// testdata: эталоны круга — testdata/format/<имя>.yaml. MAPFILE_GOLDEN=write — тест пишет эталоны заново: после
// новой копии утилиты (layer-tools/sync.sh).
func examples() map[string]string {
	root := filepath.Join("..", "..", "..", "..", "..", "layer-tools", "xpm-deep-dive")
	out := map[string]string{"clinic": filepath.Join("testdata", "v2.1.3", "clinic", "map.yaml")}
	for _, name := range []string{"zapis-k-vrachu", "dozvon-v-kliniku", "zabor-biomateriala"} {
		out[name] = filepath.Join(root, "examples", "clinic", name, "map.yaml")
	}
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
			goldenPath := filepath.Join("testdata", "format", name+".yaml")

			got, err := mapfile.New().Format(src)

			require.NoError(t, err)
			if os.Getenv("MAPFILE_GOLDEN") == "write" {
				require.NoError(t, os.WriteFile(goldenPath, got, 0o600))
			}
			golden, err := os.ReadFile(goldenPath)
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

// Подпись ветки в строке таблицы решений писатель ставит за переход, как в схеме: cells, to, label.
func TestFormat_TableRowLabel(t *testing.T) {
	t.Parallel()
	row := "        - cells: [Да]\n          to: \"1\"\n          label: Да\n"
	require.Contains(t, base, row)

	got, err := mapfile.New().Format([]byte(strings.Replace(base, row,
		"        - label: Да\n          to: \"1\"\n          cells: [Да]\n", 1)))

	require.NoError(t, err)
	require.Contains(t, string(got), row)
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
