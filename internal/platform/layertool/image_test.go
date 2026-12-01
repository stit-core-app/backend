package layertool_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Стадия layer и база финала у стека e2e — те же, что у образа релиза: e2e проверяет утилиту слоя образа релиза, а
// digest и флаги pip правят в Dockerfile.
func TestImage_LayerStageAsRelease(t *testing.T) {
	t.Parallel()
	release := layerStage(t, "Dockerfile")
	require.NotEmpty(t, release)
	require.Equal(t, release, layerStage(t, filepath.Join("test", "stack", "Dockerfile.service")))
}

// layerStage — строки стадии «FROM … AS layer» без комментариев и пустых и строка FROM следующей за ней стадии.
func layerStage(t *testing.T, name string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", name))
	require.NoError(t, err)
	var stage []string
	for _, line := range strings.Split(string(data), "\n") {
		from := strings.HasPrefix(line, "FROM ")
		switch {
		case from && strings.HasSuffix(line, " AS layer"):
			stage = []string{line}
		case len(stage) == 0, line == "", strings.HasPrefix(line, "#"):
		case from:
			return append(stage, line)
		default:
			stage = append(stage, line)
		}
	}
	require.Fail(t, "no layer stage followed by a stage", name)
	return nil
}
