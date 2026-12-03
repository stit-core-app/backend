package project_test

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
)

func TestNewMapFolder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		slug    string
		access  project.Access
		reason  string
		wantErr error
	}{
		{"editable", "clinic", project.AccessEditable, "", nil},
		{"read only with a reason", "how-to-2", project.AccessReadOnly, "Карту приносит приложение", nil},
		{"slug at the limit", strings.Repeat("a", 100), project.AccessEditable, "", nil},
		{"slug over the limit", strings.Repeat("a", 101), project.AccessEditable, "", project.ErrInvalidMapFolder},
		{"empty slug", "", project.AccessEditable, "", project.ErrInvalidMapFolder},
		{"slug in capitals", "Clinic", project.AccessEditable, "", project.ErrInvalidMapFolder},
		{"slug with a dot", "..", project.AccessEditable, "", project.ErrInvalidMapFolder},
		{"unknown access", "clinic", project.Access("hidden"), "", project.ErrInvalidMapFolder},
		{"read only without a reason", "clinic", project.AccessReadOnly, " ", project.ErrInvalidMapFolder},
		{"editable with a reason", "clinic", project.AccessEditable, "why", project.ErrInvalidMapFolder},
		{"reason over the limit", "clinic", project.AccessReadOnly, strings.Repeat("я", 201), project.ErrInvalidMapFolder},
		{"reason at the limit", "clinic", project.AccessReadOnly, strings.Repeat("я", 200), nil},
		{"NUL in the reason", "clinic", project.AccessReadOnly, "a\x00b", project.ErrInvalidMapFolder},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := project.NewMapFolder("p1", tc.slug, tc.access, tc.reason)
			require.ErrorIs(t, err, tc.wantErr)
			if tc.wantErr == nil {
				require.Equal(t, &project.MapFolder{
					ProjectID: "p1", Slug: tc.slug, Access: tc.access, ReadOnlyReason: tc.reason, Files: []project.Fingerprint{}, Sync: project.SyncOK,
				}, got)
				require.Equal(t, "xpm:map:"+tc.slug, got.Ref())
			}
		})
	}
}

// Файлы карты — файл слоя и файлы общего контекста в папке карты, подготовка и учёт записей — в ветке state.
func TestMapFiles(t *testing.T) {
	t.Parallel()
	require.Equal(t, []string{
		"docs/xpm/clinic/map.yaml", "docs/xpm/clinic/map.comments.yaml", "docs/xpm/clinic/map.changes.yaml",
		"docs/xpm/clinic/map.marks.yaml", "docs/xpm/clinic/map.findings.yaml",
		".claude/skills/entrypoint/state/xpm/clinic/prep.yaml", ".claude/skills/entrypoint/state/xpm/clinic/transcripts.yaml",
	}, project.MapFiles("clinic"))
}

// Файлы для показа — файлы карты и map.md сразу после файла слоя; файлы карты от этого не меняются.
func TestFolderFiles(t *testing.T) {
	t.Parallel()
	require.Equal(t, []string{
		"docs/xpm/clinic/map.yaml", "docs/xpm/clinic/map.md", "docs/xpm/clinic/map.comments.yaml",
		"docs/xpm/clinic/map.changes.yaml", "docs/xpm/clinic/map.marks.yaml", "docs/xpm/clinic/map.findings.yaml",
		".claude/skills/entrypoint/state/xpm/clinic/prep.yaml", ".claude/skills/entrypoint/state/xpm/clinic/transcripts.yaml",
	}, project.FolderFiles("clinic"))
	require.Len(t, project.MapFiles("clinic"), 7)
}

// Файлы для показа сверены с отпечатками папки: у map.md отпечатка нет, файл, изменённый мимо приложения, и файл,
// который не прочитан (комментарии), — Changed, у пропавшего — ни хэша, ни изменения; состояние папки — по сверке, вход
// не меняется.
func TestMapFolder_Browse(t *testing.T) {
	t.Parallel()
	content := map[string]string{"map.yaml": "xpm: 4\n", "map.md": "# Карта\n", "prep.yaml": "prep: 1\n"}
	var mapFiles []project.MapFile
	for _, name := range project.MapFiles("clinic") {
		data, ok := content[path.Base(name)]
		mapFiles = append(mapFiles, project.MapFile{Name: name, Data: []byte(data), Absent: !ok})
	}
	f, err := project.NewMapFolder("p1", "clinic", project.AccessEditable, "")
	require.NoError(t, err)
	require.NoError(t, f.RecordLoaded(project.Fingerprints(mapFiles), stamp))
	content["prep.yaml"] = "prep: 2\n"
	var files []project.FolderFile
	for _, name := range project.FolderFiles("clinic") {
		data, ok := content[path.Base(name)]
		files = append(files, project.FolderFile{MapFile: project.MapFile{Name: name, Data: []byte(data), Absent: !ok}})
	}
	files[2] = project.FolderFile{MapFile: project.MapFile{Name: files[2].Name}, Unreadable: true}
	sum := func(s string) string {
		h := sha256.Sum256([]byte(s))
		return hex.EncodeToString(h[:])
	}

	got := f.Browse(files)

	type check struct {
		sha              string
		tracked, changed bool
	}
	want := []check{
		{sum("xpm: 4\n"), true, false},
		{sum("# Карта\n"), false, false},
		{"", true, true},
		{"", true, false},
		{"", true, false},
		{"", true, false},
		{sum("prep: 2\n"), true, true},
		{"", true, false},
	}
	require.Len(t, got, len(want))
	for i, g := range got {
		require.Equal(t, files[i].MapFile, g.MapFile)
		seen := check{g.SHA256, g.Tracked, g.Changed}
		require.Equal(t, want[i], seen, g.Name)
		require.Empty(t, files[i].SHA256, "the input stays as it is")
	}
	require.Equal(t, project.SyncChanged, f.Sync)
}

// Отпечаток — sha256 содержимого по порядку файлов; у файла, которого нет, хэша нет, у пустого файла — есть.
func TestFingerprints(t *testing.T) {
	t.Parallel()
	got := project.Fingerprints([]project.MapFile{
		{Name: "a", Data: []byte("abc")}, {Name: "b", Absent: true}, {Name: "c", Data: []byte{}},
	})
	require.Equal(t, []project.Fingerprint{
		{Name: "a", SHA256: "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"},
		{Name: "b"},
		{Name: "c", SHA256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
	}, got)
	require.Equal(t, []project.Fingerprint{}, project.Fingerprints(nil))
}

// loadedFolder — папка после загрузки: map.yaml и подготовка есть, остальных файлов нет.
func loadedFolder(t *testing.T) *project.MapFolder {
	t.Helper()
	f, err := project.NewMapFolder("p1", "clinic", project.AccessEditable, "")
	require.NoError(t, err)
	require.NoError(t, f.RecordLoaded(disk(map[string]string{"map.yaml": "m1", "prep.yaml": "p1"}), stamp))
	return f
}

var stamp = project.LoadStamp{By: "агент", At: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}

// disk — отпечатки всех файлов карты clinic: из hashes по имени файла, остальных нет.
func disk(hashes map[string]string) []project.Fingerprint {
	out := []project.Fingerprint{}
	for _, name := range project.MapFiles("clinic") {
		out = append(out, project.Fingerprint{Name: name, SHA256: hashes[name[strings.LastIndex(name, "/")+1:]]})
	}
	return out
}

// Сверка видит изменённый, появившийся и пропавший файл; без файла слоя файлов нет.
func TestMapFolder_Compare(t *testing.T) {
	t.Parallel()
	f := loadedFolder(t)
	tests := []struct {
		name string
		disk map[string]string
		want project.Comparison
	}{
		{"same files", map[string]string{"map.yaml": "m1", "prep.yaml": "p1"}, project.Comparison{Changed: []string{}}},
		{
			"edited map",
			map[string]string{"map.yaml": "m2", "prep.yaml": "p1"},
			project.Comparison{Changed: []string{"docs/xpm/clinic/map.yaml"}},
		},
		{
			"new comments file",
			map[string]string{"map.yaml": "m1", "prep.yaml": "p1", "map.comments.yaml": "c1"},
			project.Comparison{Changed: []string{"docs/xpm/clinic/map.comments.yaml"}},
		},
		{
			"prep removed",
			map[string]string{"map.yaml": "m1"},
			project.Comparison{Changed: []string{".claude/skills/entrypoint/state/xpm/clinic/prep.yaml"}},
		},
		{
			"no map file",
			map[string]string{"prep.yaml": "p1"},
			project.Comparison{Missing: true, Changed: []string{"docs/xpm/clinic/map.yaml"}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, f.Compare(disk(tc.disk)))
		})
	}
	before := *loadedFolder(t)
	f.Compare(disk(nil))
	require.Equal(t, &before, f, "the comparison does not change the folder")

	fresh, err := project.NewMapFolder("p1", "clinic", project.AccessEditable, "")
	require.NoError(t, err)
	require.Equal(t, project.Comparison{Changed: []string{"docs/xpm/clinic/map.yaml"}},
		fresh.Compare(disk(map[string]string{"map.yaml": "m1"})), "a folder without loads sees every file on the disk as new")
	require.Equal(t, project.Comparison{Changed: []string{}}, fresh.Compare(disk(nil)),
		"a new map waits for its first write: no file of it is missing")
}

// Итог сверки: нет файла слоя — нет файлов, изменения — изменены, записи без файлов — отстают, иначе — в порядке.
func TestMapFolder_NoteDisk(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		c        project.Comparison
		revision int
		want     project.Sync
	}{
		{"missing wins", project.Comparison{Missing: true, Changed: []string{"x"}}, 1, project.SyncMissing},
		{"changed", project.Comparison{Changed: []string{"x"}}, 1, project.SyncChanged},
		{"behind", project.Comparison{}, 1, project.SyncBehind},
		{"in order", project.Comparison{}, 0, project.SyncOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := loadedFolder(t)
			f.Revision = tc.revision
			f.NoteDisk(tc.c)
			require.Equal(t, tc.want, f.Sync)
		})
	}
}

// Загрузка: отпечатки и отметка — новые, файлы совпадают с базой, состояние — в порядке.
func TestMapFolder_RecordLoaded(t *testing.T) {
	t.Parallel()
	f := loadedFolder(t)
	f.Revision, f.Sync = 3, project.SyncChanged
	files := disk(map[string]string{"map.yaml": "m2"})
	later := project.LoadStamp{By: "Анна", At: stamp.At.Add(time.Hour)}

	require.NoError(t, f.RecordLoaded(files, later))

	require.Equal(t, files, f.Files)
	require.Equal(t, &later, f.Loaded)
	require.Equal(t, 3, f.WrittenRevision)
	require.Equal(t, project.SyncOK, f.Sync)
	files[0].SHA256 = "changed later"
	require.Equal(t, "m2", f.Files[0].SHA256, "the folder keeps its own copy of the fingerprints")
}

func TestMapFolder_RecordLoaded_InvalidStamp(t *testing.T) {
	t.Parallel()
	for _, s := range []project.LoadStamp{
		{By: "", At: stamp.At},
		{By: " ", At: stamp.At},
		{By: "a\x00b", At: stamp.At},
		{By: strings.Repeat("я", 201), At: stamp.At},
		{By: "агент"},
	} {
		f := loadedFolder(t)
		before := *f
		require.ErrorIs(t, f.RecordLoaded(disk(nil), s), project.ErrInvalidMapFolder, "stamp %+v", s)
		require.Equal(t, &before, f, "a refused load changes nothing")
	}
	f := loadedFolder(t)
	require.NoError(t, f.RecordLoaded(disk(nil), project.LoadStamp{By: strings.Repeat("я", 200), At: stamp.At}))
}

// Запись проходит в карту на запись, когда файлы не изменены мимо приложения и вид открыт после последней загрузки:
// отметка вида — та же, что у папки, а папке без загрузок вид без отметки.
func TestMapFolder_GateWrite(t *testing.T) {
	t.Parallel()
	seen, earlier := stamp.At, stamp.At.Add(-time.Second)
	nearLater, nearEarlier := stamp.At.Add(999*time.Microsecond), stamp.At.Add(-999*time.Microsecond)
	msLater, msEarlier := stamp.At.Add(time.Millisecond), stamp.At.Add(-time.Millisecond)
	tests := []struct {
		name   string
		folder func(f *project.MapFolder)
		seen   *time.Time
		want   error
	}{
		{"view after the last load", func(*project.MapFolder) {}, &seen, nil},
		{"files behind the base", func(f *project.MapFolder) { f.Sync = project.SyncBehind }, &seen, nil},
		{"never loaded, view without a load", func(f *project.MapFolder) { f.Loaded = nil }, nil, nil},
		{"the load through a millisecond clock, later", func(*project.MapFolder) {}, &nearLater, nil},
		{"the load through a millisecond clock, earlier", func(*project.MapFolder) {}, &nearEarlier, nil},
		{"read-only", func(f *project.MapFolder) { f.Access, f.Sync = project.AccessReadOnly, project.SyncChanged }, &seen, project.ErrReadOnly},
		{"files changed", func(f *project.MapFolder) { f.Sync = project.SyncChanged }, &earlier, project.ErrFilesChanged},
		{"files missing", func(f *project.MapFolder) { f.Sync = project.SyncMissing }, &seen, project.ErrFilesChanged},
		{"view before the last load", func(*project.MapFolder) {}, &earlier, project.ErrStaleView},
		{"a millisecond after the load", func(*project.MapFolder) {}, &msLater, project.ErrStaleView},
		{"a millisecond before the load", func(*project.MapFolder) {}, &msEarlier, project.ErrStaleView},
		{"view without the load", func(*project.MapFolder) {}, nil, project.ErrStaleView},
		{"view of a load the folder does not have", func(f *project.MapFolder) { f.Loaded = nil }, &seen, project.ErrStaleView},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := loadedFolder(t)
			tc.folder(f)
			before := *f

			err := f.GateWrite(true, tc.seen)

			require.ErrorIs(t, err, tc.want)
			require.Equal(t, &before, f, "the gate does not change the folder")
		})
	}
	same := stamp.At.In(time.FixedZone("MSK", 3*3600))
	require.NoError(t, loadedFolder(t).GateWrite(true, &same), "the same instant in another zone is the same load")
}

// Проект в архиве закрывает запись раньше прочих причин — и у правимой карты, и у карты только для чтения.
func TestMapFolder_GateWrite_Archived(t *testing.T) {
	t.Parallel()
	seen := stamp.At
	f := loadedFolder(t)
	before := *f

	require.ErrorIs(t, f.GateWrite(false, &seen), project.ErrProjectArchived)
	require.Equal(t, &before, f, "the gate does not change the folder")
	f.Access, f.Sync = project.AccessReadOnly, project.SyncChanged
	require.ErrorIs(t, f.GateWrite(false, nil), project.ErrProjectArchived)
}

// Запись в карту: счётчик записей растёт, файлы отстают от базы до следующей записи файлов.
func TestMapFolder_NoteWrite(t *testing.T) {
	t.Parallel()
	f := loadedFolder(t)
	f.Revision, f.WrittenRevision = 2, 2

	f.NoteWrite()

	require.Equal(t, 3, f.Revision)
	require.Equal(t, 2, f.WrittenRevision)
	require.Equal(t, project.SyncBehind, f.Sync)
}

// Файлы отстают от базы, пока записанный счётчик меньше счётчика записей.
func TestMapFolder_Behind(t *testing.T) {
	t.Parallel()
	f := loadedFolder(t)
	require.False(t, f.Behind())
	f.NoteWrite()
	require.True(t, f.Behind())
}

// Перед записью файл, совпавший с записанным или с тем, что пишется, — не изменение; другой — изменение, без файла
// слоя файлов нет. Состояние папки сверка не меняет.
func TestMapFolder_CompareWrite(t *testing.T) {
	t.Parallel()
	f := loadedFolder(t)
	written := []project.Fingerprint{
		{Name: "docs/xpm/clinic/map.yaml", SHA256: "m2"}, {Name: "docs/xpm/clinic/map.changes.yaml", SHA256: "c2"},
	}
	tests := []struct {
		name string
		disk map[string]string
		want project.Comparison
	}{
		{"as recorded", map[string]string{"map.yaml": "m1", "prep.yaml": "p1"}, project.Comparison{Changed: []string{}}},
		{"written before a failure", map[string]string{"map.yaml": "m2", "map.changes.yaml": "c2", "prep.yaml": "p1"}, project.Comparison{Changed: []string{}}},
		{"map edited by hand", map[string]string{"map.yaml": "m3", "prep.yaml": "p1"}, project.Comparison{Changed: []string{"docs/xpm/clinic/map.yaml"}}},
		{"changes of another hand", map[string]string{"map.yaml": "m1", "map.changes.yaml": "c3", "prep.yaml": "p1"}, project.Comparison{Changed: []string{"docs/xpm/clinic/map.changes.yaml"}}},
		{"prep edited", map[string]string{"map.yaml": "m2", "prep.yaml": "p2"}, project.Comparison{Changed: []string{".claude/skills/entrypoint/state/xpm/clinic/prep.yaml"}}},
		{"no map file", map[string]string{"prep.yaml": "p1"}, project.Comparison{Missing: true, Changed: []string{"docs/xpm/clinic/map.yaml"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, f.CompareWrite(disk(tc.disk), written))
		})
	}
	before := *loadedFolder(t)
	f.CompareWrite(disk(nil), written)
	require.Equal(t, &before, f, "the comparison does not change the folder")
}

// Файлы диска, совпавшие с тем, что пишет приложение, — записанные: их отпечатки ложатся на место прежних, а
// отпечатка, которого у папки нет, — следом; остальные файлы и счётчики не трогаются.
func TestMapFolder_AdoptWritten(t *testing.T) {
	t.Parallel()
	f := loadedFolder(t)
	f.Files = f.Files[:len(f.Files)-1]
	written := []project.Fingerprint{
		{Name: "docs/xpm/clinic/map.yaml", SHA256: "m2"},
		{Name: ".claude/skills/entrypoint/state/xpm/clinic/transcripts.yaml", SHA256: "t2"},
		{Name: "docs/xpm/clinic/map.changes.yaml", SHA256: "c2"},
	}
	onDisk := disk(map[string]string{"map.yaml": "m2", "map.comments.yaml": "k3", "map.changes.yaml": "c3", "prep.yaml": "p1", "transcripts.yaml": "t2"})
	want := disk(map[string]string{"map.yaml": "m2", "prep.yaml": "p1", "transcripts.yaml": "t2"})

	f.AdoptWritten(onDisk, written)

	require.Equal(t, want, f.Files, "only the files the application writes are adopted")
	require.Equal(t, []any{0, 0, project.SyncOK}, []any{f.Revision, f.WrittenRevision, f.Sync})
}

// Запись файлов из базы: отпечатки — диска, где записанные файлы новые, время записи, счётчики сравнялись, файлы в
// порядке; папка держит свою копию отпечатков.
func TestMapFolder_RecordWritten(t *testing.T) {
	t.Parallel()
	f := loadedFolder(t)
	f.NoteWrite()
	f.NoteWrite()
	onDisk := disk(map[string]string{"map.yaml": "m1", "map.comments.yaml": "k1", "prep.yaml": "p1"})
	at := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)

	f.RecordWritten(onDisk, []project.Fingerprint{
		{Name: "docs/xpm/clinic/map.yaml", SHA256: "m2"}, {Name: "docs/xpm/clinic/map.changes.yaml", SHA256: "c1"},
	}, at)

	require.Equal(t, disk(map[string]string{"map.yaml": "m2", "map.changes.yaml": "c1", "map.comments.yaml": "k1", "prep.yaml": "p1"}), f.Files)
	require.Equal(t, []int{2, 2}, []int{f.Revision, f.WrittenRevision})
	require.Equal(t, &at, f.WrittenAt)
	require.Equal(t, project.SyncOK, f.Sync)
	onDisk[0].SHA256 = "x"
	require.Equal(t, "m2", f.Files[0].SHA256, "the folder keeps its own copy")
}

// Нетронутая папка — после загрузки этим загрузчиком записей в карту не было, а файлы карты на диске — загруженные.
func TestMapFolder_Pristine(t *testing.T) {
	t.Parallel()
	same := disk(map[string]string{"map.yaml": "m1", "prep.yaml": "p1"})
	require.True(t, loadedFolder(t).Pristine("агент", same))
	require.False(t, loadedFolder(t).Pristine("приложение", same), "loaded by another")
	edited := loadedFolder(t)
	edited.Revision = 1
	require.False(t, edited.Pristine("агент", same), "written in the app after the load")
	written := loadedFolder(t)
	written.RecordWritten(written.Files, nil, stamp.At)
	require.False(t, written.Pristine("агент", same), "the app wrote the files of the folder")
	fresh, err := project.NewMapFolder("p1", "clinic", project.AccessEditable, "")
	require.NoError(t, err)
	require.False(t, fresh.Pristine("агент", disk(nil)), "never loaded")
	require.False(t, loadedFolder(t).Pristine("агент", disk(map[string]string{"map.yaml": "m2", "prep.yaml": "p1"})), "changed on disk")
	require.False(t, loadedFolder(t).Pristine("агент", disk(map[string]string{"map.yaml": "m1"})), "a file gone from disk")
	layerless := &project.MapFolder{Slug: "clinic", Files: disk(map[string]string{"prep.yaml": "p1"}), Loaded: &stamp}
	require.False(t, layerless.Pristine("агент", disk(map[string]string{"prep.yaml": "p1"})), "no layer file")
}
