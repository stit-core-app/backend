package layertool_test

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

// schemaPaths — схемы слоя в форке стратегии и их копии: утилиты в репо и прежних тегов в testdata/<тег>/.
var schemaPaths = []struct{ fork, copy, old string }{
	{".claude/skills/xpm-deep-dive/schemas/map.schema.json", "xpm-deep-dive/schemas/map.schema.json", "map.schema.json"},
	{".claude/skills/xpm-deep-dive/schemas/prep.schema.json", "xpm-deep-dive/schemas/prep.schema.json", "prep.schema.json"},
	{".claude/skills/method-context/schemas/context.schema.json", "method-context/schemas/context.schema.json", "context.schema.json"},
}

// writeSchemas — схемы слоя в форк: утилиты в репо или, tag, прежнего тега из testdata.
func writeSchemas(t *testing.T, fork, tag string) {
	t.Helper()
	for _, p := range schemaPaths {
		src := filepath.Join("..", "..", "..", "layer-tools", p.copy)
		if tag != "" {
			src = filepath.Join("testdata", tag, p.old)
		}
		data, err := os.ReadFile(src)
		require.NoError(t, err)
		writeFile(t, filepath.Join(fork, filepath.FromSlash(p.fork)), string(data))
	}
}

// VerifyFork пускает форк, чьи схемы — тега утилиты или прежнего тега шаблона с тем же номером формата: v2.0.0 —
// первого в описи, v2.1.3 — последнего без вида карты. Схему вида карты (view.schema.json) VerifyFork не сверяет:
// форку она не нужна и не мешает.
func TestVerifyFork_Known(t *testing.T) {
	t.Parallel()
	for _, tag := range []string{"", "v2.0.0", "v2.1.3"} {
		s := newSandbox(t, fake{})
		writeSchemas(t, s.fork, tag)
		require.NoError(t, s.tool(t).VerifyFork(t.Context(), s.fork), "schemas of %q", tag)
	}
	s := newSandbox(t, fake{})
	writeFile(t, filepath.Join(s.fork, ".claude", "skills", "xpm-deep-dive", "schemas", "view.schema.json"), "{")
	require.NoError(t, s.tool(t).VerifyFork(t.Context(), s.fork), "a view schema of any kind")
}

// Схемы нет, она другого номера формата, правленая, без номера или не JSON — ErrFormatVersionMismatch; ссылка, папка
// и файл сверх предела на месте схемы — ErrForkFile; схема без права чтения и отменённый ctx — своя ошибка, не
// несовпадение формата; форк вне папки проектов — ErrOutsideProjects.
func TestVerifyFork_Refused(t *testing.T) {
	t.Parallel()
	prep := filepath.FromSlash(schemaPaths[1].fork)
	for _, tc := range []struct {
		name     string
		edit     func(t *testing.T, fork string)
		ctx      func(ctx context.Context) context.Context
		err      error
		words    string
		mismatch bool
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
		}, err: layertool.ErrFormatVersionMismatch, words: "xpm-prep format 4 in the strategy", mismatch: true},
		{name: "edited schema", edit: func(t *testing.T, fork string) {
			data, err := os.ReadFile(filepath.Join(fork, prep))
			require.NoError(t, err)
			writeFile(t, filepath.Join(fork, prep), string(data)+"\n")
		}, err: layertool.ErrFormatVersionMismatch, words: "xpm-prep schema is newer than the utility", mismatch: true},
		{name: "no version", edit: func(t *testing.T, fork string) {
			writeFile(t, filepath.Join(fork, prep), `{"properties": {"map": {"type": "string"}}}`)
		}, err: layertool.ErrFormatVersionMismatch, words: "xpm-prep format 0", mismatch: true},
		{name: "not json", edit: func(t *testing.T, fork string) {
			writeFile(t, filepath.Join(fork, prep), "{")
		}, err: layertool.ErrFormatVersionMismatch, words: "xpm-prep format 0", mismatch: true},
		{name: "no schema", edit: func(t *testing.T, fork string) {
			require.NoError(t, os.Remove(filepath.Join(fork, filepath.FromSlash(schemaPaths[0].fork))))
		}, err: fs.ErrNotExist, words: "xpm: ", mismatch: true},
		{name: "not a file", edit: func(t *testing.T, fork string) {
			path := filepath.Join(fork, filepath.FromSlash(schemaPaths[2].fork))
			require.NoError(t, os.Remove(path))
			require.NoError(t, os.Mkdir(path, 0o755))
		}, err: layertool.ErrForkFile, words: "context.schema.json"},
		{name: "schema link outside", edit: func(t *testing.T, fork string) {
			data, err := os.ReadFile(filepath.Join(fork, prep))
			require.NoError(t, err)
			outside := filepath.Join(t.TempDir(), "prep.schema.json")
			writeFile(t, outside, string(data))
			require.NoError(t, os.Remove(filepath.Join(fork, prep)))
			symlink(t, outside, filepath.Join(fork, prep))
		}, err: layertool.ErrForkFile, words: "prep.schema.json"},
		{name: "schema over the limit", edit: func(t *testing.T, fork string) {
			writeFile(t, filepath.Join(fork, prep), strings.Repeat(" ", 1<<20+1))
		}, err: layertool.ErrForkFile, words: "over 1048576 bytes"},
		{name: "unreadable schema", edit: func(t *testing.T, fork string) {
			require.NoError(t, os.Chmod(filepath.Join(fork, prep), 0o000))
		}, err: fs.ErrPermission, words: "prep.schema.json"},
		{name: "canceled context", ctx: func(ctx context.Context) context.Context {
			ctx, cancel := context.WithCancel(ctx)
			cancel()
			return ctx
		}, err: context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newSandbox(t, fake{})
			if tc.edit != nil {
				tc.edit(t, s.fork)
			}
			ctx := t.Context()
			if tc.ctx != nil {
				ctx = tc.ctx(ctx)
			}
			err := s.tool(t).VerifyFork(ctx, s.fork)
			require.ErrorIs(t, err, tc.err)
			require.ErrorContains(t, err, tc.words)
			if tc.mismatch {
				require.ErrorIs(t, err, layertool.ErrFormatVersionMismatch)
			} else {
				require.NotErrorIs(t, err, layertool.ErrFormatVersionMismatch)
			}
		})
	}

	s := newSandbox(t, fake{})
	outside := t.TempDir()
	writeSchemas(t, outside, "")
	require.ErrorIs(t, s.tool(t).VerifyFork(t.Context(), outside), layertool.ErrOutsideProjects)
}
