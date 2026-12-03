package layertool_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

// mergeOut — вывод кода слияния: файл находок и списки ключей.
const mergeOut = `{"file": "context: 1\nmap: xpm:map:clinic\nfindings: []\n",
 "added": [{"code": "XPM-A12", "ref": "xpm:point:clinic/3", "field": "name"}], "updated": [], "removed": [],
 "report": [{"code": "XPM-A14", "ref": "xpm:point:clinic/9", "field": null}], "taken": [], "neighbor": [], "lost": []}`

// mergeSandbox — песочница, где xpm.py — индекс, а context.py — помощник слияния со своим поведением.
func mergeSandbox(t *testing.T, index, merge fake) sandbox {
	t.Helper()
	s := newSandbox(t, index)
	writeFile(t, filepath.Join(s.tools, "method-context", "scripts", "context.py"), spec(t, merge))
	return s
}

// Merge: снимок форка, где карта — из базы, а файл находок — из базы или его нет, хотя на диске он есть; индекс карты —
// xpm.py index --json того же снимка, слияние — код помощника с файлом находок, прогоном, индексом, корнем снимка и
// адресом карты. Итог — файл и списки ключей, снимка после слияния нет.
func TestMerge(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		findings []byte
		want     string
	}{
		{name: "no findings in the base", want: ""},
		{name: "findings of the base", findings: []byte("context: 1\nmap: xpm:map:clinic\n"), want: "context: 1\nmap: xpm:map:clinic\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			seen, record := t.TempDir(), filepath.Join(t.TempDir(), "call.json")
			s := mergeSandbox(t, fake{Stdout: `{"docs/xpm/clinic": {}}`}, fake{Stdout: mergeOut, Record: record, Copy: seen})
			writeFile(t, filepath.Join(s.fork, "docs", "xpm", "clinic", "map.findings.yaml"), "context: 1\nmap: руками\n")
			source := []byte("xpm: 4\nmap: {name: База}\n")

			got, err := s.tool(t).Merge(t.Context(), s.fork, "clinic", source, tc.findings, []byte(`{"audit": "xpm-audit"}`))
			require.NoError(t, err)

			require.Equal(t, &layertool.Merged{
				File:    []byte("context: 1\nmap: xpm:map:clinic\nfindings: []\n"),
				Added:   []layertool.Key{{Code: "XPM-A12", Ref: "xpm:point:clinic/3", Field: "name"}},
				Updated: []layertool.Key{}, Removed: []layertool.Key{}, Taken: []layertool.Key{}, Neighbor: []layertool.Key{},
				Lost:   []layertool.Key{},
				Report: []layertool.Key{{Code: "XPM-A14", Ref: "xpm:point:clinic/9"}},
			}, got)
			data, err := os.ReadFile(filepath.Join(seen, "docs", "xpm", "clinic", "map.yaml"))
			require.NoError(t, err)
			require.Equal(t, string(source), string(data), "the map of the snapshot is the one from the base")
			data, err = os.ReadFile(filepath.Join(seen, "docs", "xpm", "clinic", "map.findings.yaml"))
			if tc.findings == nil {
				require.ErrorIs(t, err, os.ErrNotExist, "no findings in the base — none in the snapshot")
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.want, string(data))
			}
			data, err = os.ReadFile(filepath.Join(seen, "run.json"))
			require.NoError(t, err)
			require.JSONEq(t, `{"audit": "xpm-audit"}`, string(data))
			data, err = os.ReadFile(filepath.Join(seen, "index.json"))
			require.NoError(t, err)
			require.JSONEq(t, `{"docs/xpm/clinic": {}}`, string(data), "the index is the output of xpm.py index")

			var c call
			data, err = os.ReadFile(record)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(data, &c))
			snapshot := c.Args[len(c.Args)-2]
			require.Equal(t, []string{
				"-I", "-B", "-c", c.Args[3], filepath.Join(s.tools, "method-context", "scripts", "context.py"),
				filepath.Join(snapshot, "docs", "xpm", "clinic", "map.findings.yaml"), filepath.Join(snapshot, "run.json"),
				filepath.Join(snapshot, "index.json"), snapshot, "xpm:map:clinic",
			}, c.Args)
			require.Contains(t, c.Args[3], "merge_file(path, run.get(\"findings\"), run")
			require.True(t, slices.Contains(c.Env, "CONTEXT_NOVENV=1"))
			require.Empty(t, s.snapshots(t), "the snapshot is gone after the merge")
		})
	}
}

// Записей после слияния не осталось — файла нет: File — nil.
func TestMerge_NoFile(t *testing.T) {
	t.Parallel()
	out := strings.Replace(mergeOut, `"context: 1\nmap: xpm:map:clinic\nfindings: []\n"`, "null", 1)
	s := mergeSandbox(t, fake{Stdout: `{}`}, fake{Stdout: out})

	got, err := s.tool(t).Merge(t.Context(), s.fork, "clinic", []byte("xpm: 4\n"), []byte("context: 1\n"), []byte(`{}`))
	require.NoError(t, err)
	require.Nil(t, got.File)
	require.Equal(t, []layertool.Key{{Code: "XPM-A12", Ref: "xpm:point:clinic/3", Field: "name"}}, got.Added)
}

// Индекс зовётся xpm.py образа по карте снимка с корнем снимка.
func TestMerge_Index(t *testing.T) {
	t.Parallel()
	record := filepath.Join(t.TempDir(), "call.json")
	s := mergeSandbox(t, fake{Stdout: `{}`, Record: record}, fake{Stdout: mergeOut})

	_, err := s.tool(t).Merge(t.Context(), s.fork, "clinic", []byte("xpm: 4\n"), nil, []byte(`{}`))
	require.NoError(t, err)

	var c call
	data, err := os.ReadFile(record)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &c))
	snapshot := c.Args[6]
	require.Equal(t, []string{
		"-I", "-B", filepath.Join(s.tools, "xpm-deep-dive", "scripts", "xpm.py"), "index", "--json", "--repo", snapshot,
		filepath.Join(snapshot, "docs", "xpm", "clinic", "map.yaml"),
	}, c.Args)
}

// Отказы: помощник не сливает — ErrMergeRefused с его словами; другой код, сбой индекса, таймаут, вывод сверх предела
// или не итог — ErrLayerUtilityFailed с шагом; slug не по образцу, форк вне папки проектов, схемы форка новее, карты
// в форке нет и папки снимков нет — свои ошибки. Снимка не остаётся.
func TestMerge_Fails(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		index, merge fake
		arrange      func(t *testing.T, s *sandbox) string
		err          error
		words        string
	}{
		{
			name: "refused", index: fake{Stdout: "{}"}, merge: fake{Exit: 2, Stderr: "слияние не идёт:\nнаходка прогона 1: луч check\n"},
			err: layertool.ErrMergeRefused, words: "находка прогона 1: луч check",
		},
		{
			name: "usage", index: fake{Stdout: "{}"}, merge: fake{Exit: 2, Stderr: "context.py: нет PyYAML\n"},
			err: layertool.ErrLayerUtilityFailed, words: "merge: exit status 2: context.py: нет PyYAML",
		},
		{
			name: "index failed", index: fake{Exit: 1, Stderr: "Карта сломана\n"}, merge: fake{Stdout: mergeOut},
			err: layertool.ErrLayerUtilityFailed, words: "index: exit status 1",
		},
		{name: "timeout", index: fake{Stdout: "{}"}, merge: fake{Stdout: mergeOut, Sleep: 6000}, arrange: func(_ *testing.T, s *sandbox) string {
			s.cfg.Timeout = 2 * time.Second
			return "clinic"
		}, err: layertool.ErrLayerUtilityFailed, words: "merge: context deadline exceeded"},
		{name: "over the limit", index: fake{Stdout: "{}"}, merge: fake{Stdout: mergeOut, Repeat: 100}, arrange: func(_ *testing.T, s *sandbox) string {
			s.cfg.MaxStdout = 1000
			return "clinic"
		}, err: layertool.ErrLayerUtilityFailed, words: "merge: output over the limit"},
		{name: "not json", index: fake{Stdout: "{}"}, merge: fake{Stdout: "["}, err: layertool.ErrLayerUtilityFailed, words: "merge output"},
		{
			name: "two results", index: fake{Stdout: "{}"}, merge: fake{Stdout: mergeOut, Repeat: 2}, err: layertool.ErrLayerUtilityFailed,
			words: "not one result",
		},
		{
			name: "unknown field", index: fake{Stdout: "{}"}, merge: fake{Stdout: `{"kept": []}`}, err: layertool.ErrLayerUtilityFailed,
			words: "unknown field",
		},
		{
			name: "no list", index: fake{Stdout: "{}"}, merge: fake{Stdout: `{"file": null}`}, err: layertool.ErrLayerUtilityFailed,
			words: "without a list",
		},
		{
			name: "key without a code", index: fake{Stdout: "{}"}, merge: fake{Stdout: strings.Replace(mergeOut, `"XPM-A14"`, `""`, 1)},
			err: layertool.ErrLayerUtilityFailed, words: "without a code",
		},
		{name: "invalid slug", arrange: func(*testing.T, *sandbox) string { return "Clinic!" }, err: layertool.ErrInvalidSlug},
		{name: "outside projects", arrange: func(t *testing.T, s *sandbox) string {
			s.fork = t.TempDir()
			return "clinic"
		}, err: layertool.ErrOutsideProjects},
		{name: "newer schemas", arrange: func(t *testing.T, s *sandbox) string {
			require.NoError(t, os.Remove(filepath.Join(s.fork, filepath.FromSlash(schemaPaths[0].fork))))
			return "clinic"
		}, err: layertool.ErrFormatVersionMismatch},
		{name: "no temp dir", arrange: func(t *testing.T, s *sandbox) string {
			s.cfg.TempDir = filepath.Join(t.TempDir(), "gone")
			return "clinic"
		}, words: "layertool: snapshot:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := mergeSandbox(t, tc.index, tc.merge)
			slug := "clinic"
			if tc.arrange != nil {
				slug = tc.arrange(t, &s)
			}
			got, err := s.tool(t).Merge(t.Context(), s.fork, slug, []byte("xpm: 4\n"), nil, []byte(`{}`))
			require.Nil(t, got)
			require.Error(t, err)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
			}
			require.ErrorContains(t, err, tc.words)
			if !errors.Is(tc.err, layertool.ErrMergeRefused) {
				require.NotErrorIs(t, err, layertool.ErrMergeRefused)
			}
			require.Empty(t, s.snapshots(t))
		})
	}
}
