package layertool_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

// schemaPaths — схемы слоя в форке стратегии и их копии: утилиты в репо и тега v2.0.0 в testdata.
var schemaPaths = []struct{ fork, copy, old string }{
	{".claude/skills/xpm-deep-dive/schemas/map.schema.json", "xpm-deep-dive/schemas/map.schema.json", "map.schema.json"},
	{".claude/skills/xpm-deep-dive/schemas/prep.schema.json", "xpm-deep-dive/schemas/prep.schema.json", "prep.schema.json"},
	{".claude/skills/method-context/schemas/context.schema.json", "method-context/schemas/context.schema.json", "context.schema.json"},
}

// forkWithSchemas — форк в папке проектов песочницы со схемами утилиты в репо (old — со схемами тега v2.0.0), кроме
// схемы skip.
func forkWithSchemas(t *testing.T, s sandbox, old bool, skip string) string {
	t.Helper()
	for _, p := range schemaPaths {
		if p.fork == skip {
			continue
		}
		src := filepath.Join("..", "..", "..", "layer-tools", p.copy)
		if old {
			src = filepath.Join("testdata", "v2.0.0", p.old)
		}
		data, err := os.ReadFile(src)
		require.NoError(t, err)
		writeFile(t, filepath.Join(s.fork, p.fork), string(data))
	}
	return s.fork
}

// VerifyFork пускает форк, чьи схемы — тега утилиты или прежнего тега шаблона с тем же номером формата.
func TestVerifyFork_Known(t *testing.T) {
	t.Parallel()
	for _, old := range []bool{false, true} {
		s := newSandbox(t, fake{})
		require.NoError(t, s.tool(t).VerifyFork(forkWithSchemas(t, s, old, "")), "schemas of v2.0.0: %v", old)
	}
}

// Схема с другим номером формата, правленая, без номера, не JSON, не файл или её нет — ErrFormatVersionMismatch;
// форк вне папки проектов — ErrOutsideProjects.
func TestVerifyFork_Refused(t *testing.T) {
	t.Parallel()
	prep := ".claude/skills/xpm-deep-dive/schemas/prep.schema.json"
	for _, tc := range []struct {
		name  string
		skip  string
		edit  func(t *testing.T, fork string)
		err   error
		words string
	}{
		{name: "newer format", edit: func(t *testing.T, fork string) {
			path := filepath.Join(fork, prep)
			var schema map[string]any
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(data, &schema))
			schema["properties"].(map[string]any)["xpm-prep"] = map[string]any{"const": 4}
			data, err = json.Marshal(schema)
			require.NoError(t, err)
			writeFile(t, path, string(data))
		}, err: layertool.ErrFormatVersionMismatch, words: "xpm-prep format 4 in the strategy"},
		{name: "edited schema", edit: func(t *testing.T, fork string) {
			data, err := os.ReadFile(filepath.Join(fork, prep))
			require.NoError(t, err)
			writeFile(t, filepath.Join(fork, prep), string(data)+"\n")
		}, err: layertool.ErrFormatVersionMismatch, words: "xpm-prep schema is newer than the utility"},
		{name: "no version", edit: func(t *testing.T, fork string) {
			writeFile(t, filepath.Join(fork, prep), `{"properties": {"map": {"type": "string"}}}`)
		}, err: layertool.ErrFormatVersionMismatch, words: "xpm-prep format 0"},
		{name: "not json", edit: func(t *testing.T, fork string) {
			writeFile(t, filepath.Join(fork, prep), "{")
		}, err: layertool.ErrFormatVersionMismatch, words: "xpm-prep format 0"},
		{name: "not a file", skip: ".claude/skills/method-context/schemas/context.schema.json", edit: func(t *testing.T, fork string) {
			require.NoError(t, os.MkdirAll(filepath.Join(fork, ".claude/skills/method-context/schemas/context.schema.json"), 0o755))
		}, err: layertool.ErrFormatVersionMismatch, words: "context"},
		{
			name: "no schema", skip: ".claude/skills/xpm-deep-dive/schemas/map.schema.json", edit: func(t *testing.T, fork string) {},
			err: layertool.ErrFormatVersionMismatch, words: "xpm: ",
		},
		{name: "schema link outside", skip: prep, edit: func(t *testing.T, fork string) {
			data, err := os.ReadFile(filepath.Join("..", "..", "..", "layer-tools", "xpm-deep-dive", "schemas", "prep.schema.json"))
			require.NoError(t, err)
			outside := filepath.Join(t.TempDir(), "prep.schema.json")
			writeFile(t, outside, string(data))
			require.NoError(t, os.Symlink(outside, filepath.Join(fork, prep)))
		}, err: layertool.ErrOutsideProjects, words: "xpm-prep"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newSandbox(t, fake{})
			fork := forkWithSchemas(t, s, false, tc.skip)
			tc.edit(t, fork)
			err := s.tool(t).VerifyFork(fork)
			require.ErrorIs(t, err, tc.err)
			require.ErrorIs(t, err, layertool.ErrFormatVersionMismatch)
			require.ErrorContains(t, err, tc.words)
		})
	}

	s := newSandbox(t, fake{})
	outside := t.TempDir()
	require.ErrorIs(t, s.tool(t).VerifyFork(outside), layertool.ErrOutsideProjects)
}
