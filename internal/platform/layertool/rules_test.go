package layertool_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

const registry = `[{"code": "XPM-C06", "severity": "warning", "stable_severity": null, "act": true, "rule": "метка"},
 {"code": "XPM-E01", "severity": "error", "stable_severity": null, "act": false, "rule": "узел"}]`

// Реестр правил — rules --json скрипта копии утилиты без shell, рабочая папка — копия утилиты; поля реестра, которые
// приложению не нужны, пропускаются. Реестр у образа один: второй вызов утилиту не зовёт.
func TestRules(t *testing.T) {
	t.Parallel()
	record := filepath.Join(t.TempDir(), "call.json")
	s := newSandbox(t, fake{Stdout: registry, Record: record})
	tool := s.tool(t)

	got, err := tool.Rules(t.Context())

	require.NoError(t, err)
	require.Equal(t, []layertool.Rule{{Code: "XPM-C06", Severity: "warning", Act: true}, {Code: "XPM-E01", Severity: "error"}}, got)
	data, err := os.ReadFile(record)
	require.NoError(t, err)
	var c call
	require.NoError(t, json.Unmarshal(data, &c))
	require.Equal(t, []string{"-I", "-B", filepath.Join(s.tools, "xpm-deep-dive", "scripts", "xpm.py"), "rules", "--json"}, c.Args)
	require.Equal(t, s.tools, c.Dir)
	writeFile(t, filepath.Join(s.tools, "xpm-deep-dive", "scripts", "xpm.py"), spec(t, fake{Exit: 2}))
	again, err := tool.Rules(t.Context())
	require.NoError(t, err)
	require.Equal(t, got, again, "the registry is read once")
}

// Реестр не по форме и сбой утилиты — ErrLayerUtilityFailed, и отказ не запоминается: следующий вызов зовёт утилиту.
func TestRules_Refused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		stdout string
		exit   int
	}{
		{"utility failed", registry, 2},
		{"not json", "{", 0},
		{"empty", "[]", 0},
		{"two lists", registry + registry, 0},
		{"no code", `[{"code": "", "severity": "info", "act": false}]`, 0},
		{"unknown severity", `[{"code": "XPM-C06", "severity": "fatal", "act": false}]`, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newSandbox(t, fake{Stdout: tc.stdout, Exit: tc.exit})
			tool := s.tool(t)

			_, err := tool.Rules(t.Context())

			require.ErrorIs(t, err, layertool.ErrLayerUtilityFailed)
			writeFile(t, filepath.Join(s.tools, "xpm-deep-dive", "scripts", "xpm.py"), spec(t, fake{Stdout: registry}))
			got, err := tool.Rules(t.Context())
			require.NoError(t, err)
			require.Len(t, got, 2, "a refusal is not kept")
		})
	}
}
