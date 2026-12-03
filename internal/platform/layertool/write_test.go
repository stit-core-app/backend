package layertool_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
	"git.stit.tech/stit-core/golibinfra/testkit/logtest"
)

// Build собирает map.md утилитой на снимке, где только файл карты: аргументы — build карты снимка, форк не меняется,
// снимка после сборки нет.
func TestBuild(t *testing.T) {
	t.Parallel()
	record := filepath.Join(t.TempDir(), "call.json")
	s := newSandbox(t, fake{Build: "# Правка\n", Record: record})

	md, err := s.tool(t).Build(t.Context(), s.fork, "clinic", []byte("xpm: 4\nmap: {name: Правка}\n"))

	require.NoError(t, err)
	require.Equal(t, "# Правка\n", string(md))
	data, err := os.ReadFile(record)
	require.NoError(t, err)
	var got call
	require.NoError(t, json.Unmarshal(data, &got))
	require.Equal(t, []string{"docs/xpm/clinic/map.yaml"}, got.Files, "the snapshot holds the map file only")
	require.Equal(t, []string{"build", "--repo", got.Dir, filepath.Join(got.Dir, "docs", "xpm", "clinic", "map.yaml")}, got.Args[3:])
	require.NoFileExists(t, filepath.Join(s.fork, "docs", "xpm", "clinic", "map.md"))
	disk, err := os.ReadFile(filepath.Join(s.fork, "docs", "xpm", "clinic", "map.yaml"))
	require.NoError(t, err)
	require.Equal(t, "xpm: 4\n", string(disk))
	require.Empty(t, s.snapshots(t))
}

// Карта не собралась (код утилиты не 0), map.md нет или утилита не уложилась во время — ErrLayerUtilityFailed; slug
// не по образцу, форк вне папки проектов и схемы форка другого формата — свои отказы. Снимка после нет.
func TestBuild_Fails(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		fake  fake
		cfg   func(c *layertool.Config)
		slug  string
		fork  func(t *testing.T, s sandbox) string
		err   error
		words string
	}{
		{name: "not built", fake: fake{Stdout: "не собран: map.yaml не проходит схему\n", Exit: 1}, err: layertool.ErrLayerUtilityFailed, words: "не проходит схему"},
		{name: "no map.md", fake: fake{}, err: layertool.ErrLayerUtilityFailed, words: "map.md"},
		{name: "map.md over the limit", fake: fake{Build: "# Правка\n"}, cfg: func(c *layertool.Config) { c.MaxFile = 8 }, err: layertool.ErrLayerUtilityFailed, words: "over 8 bytes"},
		{name: "no temp directory", fake: fake{Build: "x"}, cfg: func(c *layertool.Config) { c.TempDir = filepath.Join(c.TempDir, "none") }, err: fs.ErrNotExist},
		{name: "timeout", fake: fake{Build: "x", Sleep: 10_000}, cfg: func(c *layertool.Config) { c.Timeout = 100 * time.Millisecond }, err: context.DeadlineExceeded},
		{name: "slug", fake: fake{Build: "x"}, slug: "Clinic!", err: layertool.ErrInvalidSlug},
		{name: "outside", fake: fake{Build: "x"}, fork: func(t *testing.T, _ sandbox) string { return t.TempDir() }, err: layertool.ErrOutsideProjects},
		{name: "schemas", fake: fake{Build: "x"}, fork: func(t *testing.T, s sandbox) string {
			writeSchemas(t, s.fork, false)
			prep := filepath.Join(s.fork, filepath.FromSlash(schemaPaths[1].fork))
			data, err := os.ReadFile(prep)
			require.NoError(t, err)
			writeFile(t, prep, string(data)+"\n")
			return s.fork
		}, err: layertool.ErrFormatVersionMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newSandbox(t, tc.fake)
			if tc.cfg != nil {
				tc.cfg(&s.cfg)
			}
			fork, slug := s.fork, "clinic"
			if tc.fork != nil {
				fork = tc.fork(t, s)
			}
			if tc.slug != "" {
				slug = tc.slug
			}

			md, err := s.tool(t).Build(t.Context(), fork, slug, []byte("xpm: 4\n"))

			require.ErrorIs(t, err, tc.err)
			require.ErrorContains(t, err, tc.words)
			require.Nil(t, md)
			require.Empty(t, s.snapshots(t))
		})
	}
}

// Запись — временный файл рядом и переименование: прежний файл — со своими правами, новый — с правами первого файла
// записи в своей папке, который уже есть, а без такого — 0644; файл с тем же содержимым не переписывается; временных
// файлов не остаётся; папку новой карты заводит её первая запись.
func TestWrite(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	dir := filepath.Join(s.fork, "docs", "xpm", "clinic")
	same := filepath.Join(dir, "map.comments.yaml")
	writeFile(t, same, "comments\n")
	require.NoError(t, os.Chmod(filepath.Join(dir, "map.yaml"), 0o640))
	require.NoError(t, os.Chmod(same, 0o600))
	before, err := os.Stat(same)
	require.NoError(t, err)

	err = s.tool(t).Write(t.Context(), s.fork, []layertool.File{
		{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\nmap: {name: Правка}\n")},
		{Name: "docs/xpm/clinic/map.comments.yaml", Data: []byte("comments\n")},
		{Name: "docs/xpm/clinic/map.md", Data: []byte("# Правка\n")},
	}, nil)

	require.NoError(t, err)
	for name, want := range map[string]struct {
		data string
		mode os.FileMode
	}{"map.yaml": {"xpm: 4\nmap: {name: Правка}\n", 0o640}, "map.md": {"# Правка\n", 0o640}} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err)
		require.Equal(t, want.data, string(data), name)
		info, err := os.Stat(filepath.Join(dir, name))
		require.NoError(t, err)
		require.Equal(t, want.mode, info.Mode().Perm(), name)
	}
	after, err := os.Stat(same)
	require.NoError(t, err)
	require.True(t, os.SameFile(before, after), "the file with the same content is not rewritten")
	require.Equal(t, []string{"map.comments.yaml", "map.md", "map.yaml"}, names(t, dir), "no temp files are left")

	other := filepath.Join(s.fork, "docs", "xpm", "other")
	require.NoError(t, os.Mkdir(other, 0o755))
	require.NoError(t, s.tool(t).Write(t.Context(), s.fork, []layertool.File{{Name: "docs/xpm/other/map.md", Data: []byte("# Другая\n")}}, nil))
	info, err := os.Stat(filepath.Join(other, "map.md"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o644), info.Mode().Perm(), "no file of the write is there: 0644")

	require.NoError(t, s.tool(t).Write(t.Context(), s.fork, []layertool.File{{Name: "docs/xpm/novaya/map.yaml", Data: []byte("xpm: 4\n")}}, nil))
	data, err := os.ReadFile(filepath.Join(s.fork, "docs", "xpm", "novaya", "map.yaml"))
	require.NoError(t, err)
	require.Equal(t, "xpm: 4\n", string(data), "the folder of a new map is made by its first write")
}

// Сбой до переименований — на диске ничего не меняется; сбой переименования — файлы до него новые целиком, его файл —
// прежний; временных файлов не остаётся. «Файла нет» и путь не по форме — отказ до записи, папку, которую не завести, —
// тоже; форк вне папки проектов — свой отказ.
func TestWrite_Fails(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	tool := s.tool(t)
	dir := filepath.Join(s.fork, "docs", "xpm", "clinic")
	edited := layertool.File{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\nmap: {name: Правка}\n")}

	for _, bad := range []layertool.File{
		{Name: "docs/xpm/clinic/map.yaml/x", Data: []byte("x")},
		{Name: "../outside/map.yaml", Data: []byte("x")},
		{Name: "docs/xpm/clinic/./map.md", Data: []byte("x")},
		{Name: "docs/xpm/clinic/./map.md", Absent: true},
		{Name: "docs/xpm/clinic/map.yaml/x", Absent: true},
	} {
		err := tool.Write(t.Context(), s.fork, []layertool.File{edited, bad}, nil)
		require.Error(t, err, bad.Name)
		disk, err := os.ReadFile(filepath.Join(dir, "map.yaml"))
		require.NoError(t, err)
		require.Equal(t, "xpm: 4\n", string(disk), "nothing is renamed when a file fails before the renames: %s", bad.Name)
		require.Equal(t, []string{"map.yaml"}, names(t, dir), bad.Name)
	}

	writeFile(t, filepath.Join(dir, "map.md", "x"), "x")
	err := tool.Write(t.Context(), s.fork, []layertool.File{edited, {Name: "docs/xpm/clinic/map.md", Data: []byte("# Правка\n")}}, nil)
	require.ErrorContains(t, err, "write docs/xpm/clinic/map.md")
	disk, err := os.ReadFile(filepath.Join(dir, "map.yaml"))
	require.NoError(t, err)
	require.Equal(t, string(edited.Data), string(disk), "a file renamed before the failure is whole")
	require.Equal(t, []string{"map.md", "map.yaml"}, names(t, dir), "no temp files are left")

	ro := filepath.Join(s.fork, "docs", "xpm", "ro")
	require.NoError(t, os.Mkdir(ro, 0o555))
	t.Cleanup(func() { require.NoError(t, os.Chmod(ro, 0o755)) })
	err = tool.Write(t.Context(), s.fork, []layertool.File{{Name: "docs/xpm/ro/novaya/map.yaml", Data: []byte("x")}}, nil)
	require.ErrorContains(t, err, "write docs/xpm/ro/novaya/map.yaml", "a folder that cannot be made")
	err = tool.Write(t.Context(), s.fork, []layertool.File{{Name: "docs/xpm/ro/map.yaml", Data: []byte("x")}}, nil)
	require.ErrorContains(t, err, "write docs/xpm/ro/map.yaml", "a folder that cannot be written")

	require.ErrorIs(t, tool.Write(t.Context(), t.TempDir(), []layertool.File{edited}, nil), layertool.ErrOutsideProjects)
}

// Sweep убирает только остатки оборванной записи: временный файл одного из файлов записи по образцу имени, обычный и
// изменённый раньше порога. Свежий временный файл, чужие имена, имя не по образцу и папка с таким именем остаются;
// папки нет — подметать нечего, вместо папки файл — отказ с именем файла, форк вне папки проектов — свой отказ.
func TestSweep(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	dir := filepath.Join(s.fork, "docs", "xpm", "clinic")
	before := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	files := []string{"docs/xpm/clinic/map.yaml", "docs/xpm/clinic/map.changes.yaml", "docs/xpm/clinic/map.md"}
	for name, at := range map[string]time.Time{
		".map.yaml.ABCDEFGHIJKLMNOPQRSTUVWXYZ.tmp":          before.Add(-time.Minute),
		".map.md.ABCDEFGHIJKLMNOPQRSTUVWX234567.tmp":        before.Add(-time.Hour),
		".map.changes.yaml.ABCDEFGHIJKLMNOPQRSTUVWXYZ.tmp":  before.Add(time.Minute),
		".ABCDEFGHIJKLMNOPQRSTUVWXYZ.tmp":                   before.Add(-time.Hour),
		".map.yaml.ABCDEFGHIJKLMNOPQRSTUVWXYZ":              before.Add(-time.Hour),
		".map.yaml.ABC.tmp":                                 before.Add(-time.Hour),
		".map.yaml.abcdefghijklmnopqrstuvwxyz.tmp":          before.Add(-time.Hour),
		".map.comments.yaml.ABCDEFGHIJKLMNOPQRSTUVWXYZ.tmp": before.Add(-time.Hour),
	} {
		writeFile(t, filepath.Join(dir, name), "x")
		require.NoError(t, os.Chtimes(filepath.Join(dir, name), at, at))
	}
	folder := filepath.Join(dir, ".map.md.ZYXWVUTSRQPONMLKJIHGFEDCBA.tmp")
	require.NoError(t, os.Mkdir(folder, 0o700))
	require.NoError(t, os.Chtimes(folder, before.Add(-time.Hour), before.Add(-time.Hour)))

	require.NoError(t, s.tool(t).Sweep(s.fork, files, before))

	require.Equal(t, []string{
		".ABCDEFGHIJKLMNOPQRSTUVWXYZ.tmp", ".map.changes.yaml.ABCDEFGHIJKLMNOPQRSTUVWXYZ.tmp",
		".map.comments.yaml.ABCDEFGHIJKLMNOPQRSTUVWXYZ.tmp", ".map.md.ZYXWVUTSRQPONMLKJIHGFEDCBA.tmp",
		".map.yaml.ABC.tmp", ".map.yaml.ABCDEFGHIJKLMNOPQRSTUVWXYZ", ".map.yaml.abcdefghijklmnopqrstuvwxyz.tmp", "map.yaml",
	}, names(t, dir), "only stale temp files of the written files are gone")
	require.NoError(t, s.tool(t).Sweep(s.fork, []string{"docs/xpm/none/map.yaml"}, before), "a new map has no folder yet")
	require.ErrorContains(t, s.tool(t).Sweep(s.fork, []string{"docs/xpm/clinic/map.yaml/x"}, before), "docs/xpm/clinic/map.yaml/x")
	require.ErrorIs(t, s.tool(t).Sweep(t.TempDir(), files, before), layertool.ErrOutsideProjects)
}

// names — имена в папке по алфавиту, со скрытыми.
func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Name()
	}
	return out
}

// Файл, изменённый, пропавший или появившийся после сверки, запись не трогает: ErrFileChanged до переименований, ни
// один файл не заменён, временных файлов нет. Файл, который не прочесть, — отказ записи; файл, который тот же, что при
// сверке, пишется.
func TestWrite_Seen(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	dir := filepath.Join(s.fork, "docs", "xpm", "clinic")
	tool := s.tool(t)
	sum := func(data string) string {
		h := sha256.Sum256([]byte(data))
		return hex.EncodeToString(h[:])
	}
	md := layertool.File{Name: "docs/xpm/clinic/map.md", Data: []byte("# Правка\n")}
	edited := layertool.File{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\nmap: {name: Правка}\n")}
	changes := layertool.File{Name: "docs/xpm/clinic/map.changes.yaml", Data: []byte("context: 1\n")}
	for name, seen := range map[string]map[string]string{
		"changed":  {edited.Name: sum("xpm: 3\n")},
		"vanished": {edited.Name: sum("xpm: 4\n"), changes.Name: sum("context: 0\n")},
		"appeared": {edited.Name: sum("xpm: 4\n"), md.Name: ""},
	} {
		if name == "appeared" {
			writeFile(t, filepath.Join(dir, "map.md"), "# руками\n")
		}
		err := tool.Write(t.Context(), s.fork, []layertool.File{edited, changes, md}, seen)
		require.ErrorIs(t, err, layertool.ErrFileChanged, name)
		disk, err := os.ReadFile(filepath.Join(dir, "map.yaml"))
		require.NoError(t, err)
		require.Equal(t, "xpm: 4\n", string(disk), name)
		require.NoError(t, os.RemoveAll(filepath.Join(dir, "map.md")))
		require.Equal(t, []string{"map.yaml"}, names(t, dir), "no temp files are left: %s", name)
	}

	require.NoError(t, os.Mkdir(filepath.Join(dir, "map.changes.yaml"), 0o700))
	err := tool.Write(t.Context(), s.fork, []layertool.File{edited, changes}, map[string]string{changes.Name: ""})
	require.ErrorContains(t, err, "write docs/xpm/clinic/map.changes.yaml", "a file the check cannot read is a write failure")
	require.NotErrorIs(t, err, layertool.ErrFileChanged)
	require.Equal(t, []string{"map.changes.yaml", "map.yaml"}, names(t, dir), "no temp files are left")
	require.NoError(t, os.Remove(filepath.Join(dir, "map.changes.yaml")))

	require.NoError(t, tool.Write(t.Context(), s.fork, []layertool.File{edited, changes}, map[string]string{edited.Name: sum("xpm: 4\n"), changes.Name: ""}))
	disk, err := os.ReadFile(filepath.Join(dir, "map.yaml"))
	require.NoError(t, err)
	require.Equal(t, string(edited.Data), string(disk), "the file that is the compared one is written")
	require.Equal(t, []string{"map.changes.yaml", "map.yaml"}, names(t, dir))
}

// Файл с Absent удаляется после переименований, когда он тот, что сверили; его и так нет — ничего. Изменённый с
// тех пор — ErrFileChanged до записи; удалить не вышло — отказ с его именем, переименованное уже на месте.
func TestWrite_Absent(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	dir := filepath.Join(s.fork, "docs", "xpm", "clinic")
	tool := s.tool(t)
	sum := func(data string) string {
		h := sha256.Sum256([]byte(data))
		return hex.EncodeToString(h[:])
	}
	edited := layertool.File{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\nmap: {name: Правка}\n")}
	gone := layertool.File{Name: "docs/xpm/clinic/map.findings.yaml", Absent: true}

	writeFile(t, filepath.Join(dir, "map.findings.yaml"), "context: 2\n")
	err := tool.Write(t.Context(), s.fork, []layertool.File{edited, gone}, map[string]string{gone.Name: sum("context: 1\n")})
	require.ErrorIs(t, err, layertool.ErrFileChanged, "a file changed since the check is not removed")
	require.Equal(t, []string{"map.findings.yaml", "map.yaml"}, names(t, dir), "nothing is renamed or removed")
	disk, err := os.ReadFile(filepath.Join(dir, "map.yaml"))
	require.NoError(t, err)
	require.Equal(t, "xpm: 4\n", string(disk))

	require.NoError(t, tool.Write(t.Context(), s.fork, []layertool.File{edited, gone}, map[string]string{gone.Name: sum("context: 2\n")}))
	require.Equal(t, []string{"map.yaml"}, names(t, dir), "the file that is the compared one is removed")
	disk, err = os.ReadFile(filepath.Join(dir, "map.yaml"))
	require.NoError(t, err)
	require.Equal(t, string(edited.Data), string(disk), "the other files are written")

	require.NoError(t, tool.Write(t.Context(), s.fork, []layertool.File{gone}, map[string]string{gone.Name: ""}), "no file — nothing to remove")
	require.Equal(t, []string{"map.yaml"}, names(t, dir))

	writeFile(t, filepath.Join(dir, "map.findings.yaml", "x"), "x")
	other := layertool.File{Name: "docs/xpm/clinic/map.md", Data: []byte("# Правка\n")}
	err = tool.Write(t.Context(), s.fork, []layertool.File{other, gone}, nil)
	require.ErrorContains(t, err, "remove docs/xpm/clinic/map.findings.yaml")
	require.Equal(t, []string{"map.findings.yaml", "map.md", "map.yaml"}, names(t, dir), "the renamed file is in place, no temp files are left")

	require.NoError(t, os.RemoveAll(filepath.Join(dir, "map.findings.yaml")))
	writeFile(t, filepath.Join(dir, "map.findings.yaml"), "context: 1\n")
	rec := logtest.Capture()
	s.cfg.Log = rec
	logged := s.tool(t)
	layertool.FailDirSync(logged, errors.New("sync failed"))
	require.NoError(t, logged.Write(t.Context(), s.fork, []layertool.File{gone}, nil))
	require.Equal(t, []string{"map.md", "map.yaml"}, names(t, dir))
	_, ok := rec.Find(slog.LevelWarn, "layertool: written files are in place, their folder is not synced to disk")
	require.True(t, ok, "a removal alone syncs its folder")
}

// Сброс папки на диск после переименований отказал: файлы уже на месте — запись не отказ, отказ — в логе; утилита без
// лога пишет так же.
func TestWrite_NotSynced(t *testing.T) {
	t.Parallel()
	s := newSandbox(t, fake{})
	dir := filepath.Join(s.fork, "docs", "xpm", "clinic")
	edited := layertool.File{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\nmap: {name: Правка}\n")}
	rec := logtest.Capture()
	s.cfg.Log = rec
	tool := s.tool(t)
	layertool.FailDirSync(tool, errors.New("sync failed"))

	require.NoError(t, tool.Write(t.Context(), s.fork, []layertool.File{edited}, nil))

	disk, err := os.ReadFile(filepath.Join(dir, "map.yaml"))
	require.NoError(t, err)
	require.Equal(t, string(edited.Data), string(disk), "the renamed file is in place")
	entry, ok := rec.Find(slog.LevelWarn, "layertool: written files are in place, their folder is not synced to disk")
	require.True(t, ok, "the failed sync is in the log")
	require.Contains(t, entry.Str("error"), "sync failed")
	require.Equal(t, []string{"map.yaml"}, names(t, dir), "no temp files are left")

	s.cfg.Log = nil
	quiet := s.tool(t)
	layertool.FailDirSync(quiet, errors.New("sync failed"))
	require.NoError(t, quiet.Write(t.Context(), s.fork, []layertool.File{{Name: edited.Name, Data: []byte("xpm: 4\n")}}, nil))
}
