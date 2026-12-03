package project_test

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/project/mocks"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/pgtest"
)

type trustedMocks struct {
	projects *mocks.MockProjectRepository
	folders  *mocks.MockMapFolderRepository
	fork     *mocks.MockStrategyFork
}

// newTrusted — Trusted на строгих моках: вызов, которого тест не ждёт, — провал; транзакция — та же ctx.
func newTrusted(t *testing.T) (*project.Trusted, trustedMocks) {
	t.Helper()
	m := trustedMocks{mocks.NewMockProjectRepository(t), mocks.NewMockMapFolderRepository(t), mocks.NewMockStrategyFork(t)}
	return project.NewTrusted(project.TrustedDeps{Projects: m.projects, Folders: m.folders, Fork: m.fork, Tx: pgtest.Identity{}}), m
}

func TestTrusted_ListMaps(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	m.fork.EXPECT().Maps(mock.Anything, resolved).Return([]string{"clinic"}, nil).Once()

	slugs, err := tr.ListMaps(context.Background(), "p1")

	require.NoError(t, err)
	require.Equal(t, []string{"clinic"}, slugs)
}

func TestTrusted_ReadMap(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	files := []project.MapFile{{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}}
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Once()

	got, err := tr.ReadMap(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, files, got)
}

// Проверка карты — утилитой слоя по пути форка проекта: находки как есть.
func TestTrusted_CheckMap(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	findings := []project.Finding{{Code: "XPM-W01", Severity: "warning", Message: "нет этапов", File: "docs/xpm/clinic/map.yaml"}}
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	files := []project.MapFile{{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}}
	m.fork.EXPECT().Check(mock.Anything, resolved, "clinic").Return(findings, files, nil).Once()

	got, read, err := tr.CheckMap(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, findings, got)
	require.Equal(t, files, read)
}

// Реестр правил — утилиты слоя, которой читают форк проекта, как есть.
func TestTrusted_CheckRules(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	rules := []project.Rule{{Code: "XPM-C06", Severity: "warning", Act: true}, {Code: "XPM-C01", Severity: "info"}}
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	m.fork.EXPECT().Rules(mock.Anything, resolved).Return(rules, nil).Once()

	got, err := tr.CheckRules(context.Background(), "p1")

	require.NoError(t, err)
	require.Equal(t, rules, got)
}

// Правка проверяется на снимке форка проекта: файл карты и файл правок — из правки, находки — как есть.
func TestTrusted_CheckMapEdit(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	findings := []project.Finding{{Code: "XPM-W01", Severity: "warning", Message: "нет этапов", File: "docs/xpm/clinic/map.yaml"}}
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	m.fork.EXPECT().CheckEdit(mock.Anything, resolved, "clinic", []project.MapFile{
		{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}, {Name: "docs/xpm/clinic/map.changes.yaml", Data: []byte("context: 1\n")},
	}).Return(findings, nil).Once()

	got, err := tr.CheckMapEdit(context.Background(), "p1", "clinic", []byte("xpm: 4\n"), []byte("context: 1\n"))

	require.NoError(t, err)
	require.Equal(t, findings, got)
}

// Папки карт проекта — из базы, когда проект есть; пишет ли приложение файлы — по форку для каждой папки.
func TestTrusted_ListMapFolders(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	other, err := project.NewMapFolder("p1", "other", project.AccessEditable, "")
	require.NoError(t, err)
	folders := []*project.MapFolder{loadedFolder(t), other}
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	m.folders.EXPECT().List(mock.Anything, "p1").Return(folders, nil).Once()
	m.fork.EXPECT().WriteAccess(mock.Anything, resolved, "clinic").Return(project.FilesWriteClosed).Once()
	m.fork.EXPECT().WriteAccess(mock.Anything, resolved, "other").Return(project.FilesWriteOpen).Once()

	got, err := tr.ListMapFolders(context.Background(), "p1")

	require.NoError(t, err)
	require.Equal(t, folders, got)
	require.Equal(t, []project.FilesWrite{project.FilesWriteClosed, project.FilesWriteOpen},
		[]project.FilesWrite{got[0].FilesWrite, got[1].FilesWrite})
}

// Файлы папки для показа — чтение форка проекта и сверка с отпечатками своей папки из перечня папок проекта.
func TestTrusted_BrowseMapFolder(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	mapFiles, folder := onDisk(t, "xpm: 4\n")
	var files []project.FolderFile
	for _, name := range project.FolderFiles("clinic") {
		files = append(files, project.FolderFile{MapFile: project.MapFile{Name: name, Absent: true}})
	}
	files[0].MapFile = mapFiles[0]
	other, err := project.NewMapFolder("p1", "other", project.AccessEditable, "")
	require.NoError(t, err)
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]*project.MapFolder{other, folder}, nil).Once()
	m.fork.EXPECT().ReadFolder(mock.Anything, resolved, "clinic").Return(files, nil).Once()
	m.fork.EXPECT().WriteAccess(mock.Anything, resolved, "clinic").Return(project.FilesWriteClosed).Once()

	got, err := tr.BrowseMapFolder(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Same(t, folder, got.Folder)
	require.Equal(t, project.FilesWriteClosed, got.Folder.FilesWrite)
	require.Empty(t, other.FilesWrite, "only the browsed folder is checked")
	require.Equal(t, resolved, got.Root)
	require.Len(t, got.Files, len(files))
	require.True(t, got.Files[0].Tracked)
	require.Equal(t, project.Fingerprints(mapFiles)[0].SHA256, got.Files[0].SHA256)
	require.Equal(t, project.SyncOK, got.Folder.Sync)

	builtin := stored(resolved)
	builtin.Origin = project.OriginBuiltin
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(builtin, nil).Once()
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]*project.MapFolder{folder}, nil).Once()
	m.fork.EXPECT().ReadFolder(mock.Anything, resolved, "clinic").Return(files, nil).Once()
	m.fork.EXPECT().WriteAccess(mock.Anything, resolved, "clinic").Return(project.FilesWriteOpen).Once()
	got, err = tr.BrowseMapFolder(context.Background(), "p1", "clinic")
	require.NoError(t, err)
	require.Empty(t, got.Root, "the builtin project has no root on the person's computer")
}

// Новая папка — заводится в транзакции; загрузка — папка под замком получает отпечатки и отметку.
func TestTrusted_RecordMapFolderSync(t *testing.T) {
	t.Parallel()
	t.Run("new folder", func(t *testing.T) {
		t.Parallel()
		tr, m := newTrusted(t)
		want := &project.MapFolder{ProjectID: "p1", Slug: "clinic", Access: project.AccessEditable, Files: []project.Fingerprint{}, Sync: project.SyncOK}
		m.projects.EXPECT().GetByID(mock.MatchedBy(pgkit.InTx), "p1").Return(stored(resolved), nil).Once()
		m.folders.EXPECT().Insert(mock.MatchedBy(pgkit.InTx), want).Return(nil).Once()

		got, err := tr.RecordMapFolderSync(context.Background(), project.RecordMapFolderSyncInput{
			ProjectID: "p1", Slug: "clinic", Outcome: project.OutcomeNew, Access: project.AccessEditable,
		})

		require.NoError(t, err)
		require.Equal(t, want, got)
	})
	t.Run("loaded", func(t *testing.T) {
		t.Parallel()
		tr, m := newTrusted(t)
		files := disk(map[string]string{"map.yaml": "m2"})
		want := loadedFolder(t)
		require.NoError(t, want.RecordLoaded(files, stamp))
		m.projects.EXPECT().GetByID(mock.MatchedBy(pgkit.InTx), "p1").Return(stored(resolved), nil).Once()
		m.folders.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(loadedFolder(t), nil).Once()
		m.folders.EXPECT().Update(mock.MatchedBy(pgkit.InTx), want).Return(nil).Once()

		got, err := tr.RecordMapFolderSync(context.Background(), project.RecordMapFolderSyncInput{
			ProjectID: "p1", Slug: "clinic", Outcome: project.OutcomeLoaded, Files: files, Stamp: stamp,
		})

		require.NoError(t, err)
		require.Equal(t, want, got)
	})
	t.Run("archived project", func(t *testing.T) {
		t.Parallel()
		tr, m := newTrusted(t)
		archived := stored(resolved)
		archived.State = project.StateArchived
		m.projects.EXPECT().GetByID(mock.MatchedBy(pgkit.InTx), "p1").Return(archived, nil).Once()

		got, err := tr.RecordMapFolderSync(context.Background(), project.RecordMapFolderSyncInput{
			ProjectID: "p1", Slug: "clinic", Outcome: project.OutcomeNew, Access: project.AccessEditable,
		})

		require.ErrorIs(t, err, project.ErrProjectArchived)
		require.Nil(t, got, "no folder of an archived project is recorded")
	})
}

// onDisk — файлы карты clinic на диске: файл слоя, остальных нет; папка, загруженная из них, — с их отпечатками.
func onDisk(t *testing.T, layer string) ([]project.MapFile, *project.MapFolder) {
	t.Helper()
	files := []project.MapFile{}
	for _, name := range project.MapFiles("clinic") {
		files = append(files, project.MapFile{Name: name, Absent: true})
	}
	files[0] = project.MapFile{Name: files[0].Name, Data: []byte(layer)}
	f, err := project.NewMapFolder("p1", "clinic", project.AccessEditable, "")
	require.NoError(t, err)
	require.NoError(t, f.RecordLoaded(project.Fingerprints(files), stamp))
	return files, f
}

// Запись открывается под замком папки: файлы сверены с диском в той же транзакции, счётчик записей вырос, файлы
// отстают от базы.
func TestTrusted_BeginMapWrite(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	files, folder := onDisk(t, "xpm: 4\n")
	_, want := onDisk(t, "xpm: 4\n")
	want.Revision, want.Sync = 1, project.SyncBehind
	lock := m.folders.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(folder, nil).Once()
	m.projects.EXPECT().GetByID(mock.MatchedBy(pgkit.InTx), "p1").Return(stored(resolved), nil).Once().NotBefore(lock)
	m.fork.EXPECT().ReadMap(mock.MatchedBy(pgkit.InTx), resolved, "clinic").Return(files, nil).Once()
	m.folders.EXPECT().Update(mock.MatchedBy(pgkit.InTx), want).Return(nil).Once()
	seen := stamp.At

	got, err := tr.BeginMapWrite(context.Background(), project.WriteMapFilesInput{ProjectID: "p1", Slug: "clinic", Source: []byte("xpm: 4\n")}, &seen)

	require.NoError(t, err)
	require.Equal(t, want, got)
}

// Файлы, которые записало приложение, а папка их не запомнила (запись отказала после переименований), совпали с
// выгрузкой базы — не изменение мимо приложения: правка проходит, у папки — их отпечатки, и запись после неё их узнает.
// Файл комментариев — из той же выгрузки.
func TestTrusted_BeginMapWrite_OwnFiles(t *testing.T) {
	t.Parallel()
	source, changes, comments := []byte("xpm: 4\n# правка\n"), []byte("context: 1\n"), []byte("comments: []\n")
	findings := []byte("context: 1\nfindings: []\n")
	tr, m := newTrusted(t)
	files, folder := onDisk(t, "xpm: 4\n")
	folder.NoteWrite()
	files[0].Data = source
	files[1] = project.MapFile{Name: files[1].Name, Data: comments}
	files[2] = project.MapFile{Name: files[2].Name, Data: changes}
	files[4] = project.MapFile{Name: files[4].Name, Data: findings}
	m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(folder, nil).Once()
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Once()
	m.folders.EXPECT().Update(mock.Anything, mock.MatchedBy(func(f *project.MapFolder) bool {
		return slices.Equal(f.Files, project.Fingerprints(files)) && f.Revision == 2 && f.WrittenRevision == 0 && f.Sync == project.SyncBehind
	})).Return(nil).Once()
	seen := stamp.At

	got, err := tr.BeginMapWrite(context.Background(), project.WriteMapFilesInput{
		ProjectID: "p1", Slug: "clinic", Source: source, Changes: changes, Comments: comments, Findings: findings,
	}, &seen)

	require.NoError(t, err)
	require.Equal(t, project.Comparison{Changed: []string{}}, got.Compare(project.Fingerprints(files)), "the next write knows the files")
}

// Слияние прогона аудита идёт в форке проекта: карта, находки базы и прогон — как пришли, итог помощника — как есть.
func TestTrusted_MergeMapFindings(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	merged := &project.MergedFindings{File: []byte("context: 1\n"), Added: []project.FindingKey{{Code: "XPM-A12", Ref: "xpm:point:clinic/3"}}}
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	m.fork.EXPECT().MergeFindings(mock.Anything, resolved, "clinic", []byte("xpm: 4\n"), []byte("context: 1\n"), []byte("{}")).
		Return(merged, nil).Once()

	got, err := tr.MergeMapFindings(context.Background(), "p1", "clinic", []byte("xpm: 4\n"), []byte("context: 1\n"), []byte("{}"))

	require.NoError(t, err)
	require.Same(t, merged, got)
}

// Папки с файлом находок — те, у которых есть его отпечаток с содержимым: файла не было при загрузке или он ушёл с
// записью — папки нет в ответе.
func TestTrusted_FindingsMapFolders(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	files, with := onDisk(t, "xpm: 4\n")
	files[4] = project.MapFile{Name: files[4].Name, Data: []byte("context: 1\n")}
	require.NoError(t, with.RecordLoaded(project.Fingerprints(files), stamp))
	_, without := onDisk(t, "xpm: 4\n")
	other, err := project.NewMapFolder("p1", "other", project.AccessEditable, "")
	require.NoError(t, err)
	other.Files = project.Fingerprints([]project.MapFile{{Name: files[4].Name, Data: []byte("context: 1\n")}})
	m.folders.EXPECT().ListAll(mock.Anything).Return([]*project.MapFolder{without, with, other}, nil).Once()

	got, err := tr.FindingsMapFolders(context.Background())

	require.NoError(t, err)
	require.Equal(t, []*project.MapFolder{with}, got, "a fingerprint of another map's file does not count")
}

// Запись файлов открывается под замком папки в транзакции вызывающего: true — файлы отстают от базы.
func TestTrusted_BeginMapFilesWrite(t *testing.T) {
	t.Parallel()
	for _, behind := range []bool{false, true} {
		tr, m := newTrusted(t)
		_, folder := onDisk(t, "xpm: 4\n")
		if behind {
			folder.NoteWrite()
		}
		m.folders.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(folder, nil).Once()

		got, err := tr.BeginMapFilesWrite(context.Background(), "p1", "clinic")

		require.NoError(t, err)
		require.Equal(t, behind, got)
	}
}

// overwriteCase — перезапись карты clinic, чей файл слоя изменили руками: показ видел этот диск, папка под замком,
// проект и файлы форка прочитаны.
func overwriteCase(t *testing.T) (*project.Trusted, trustedMocks, project.OverwriteMapFilesInput) {
	t.Helper()
	tr, m := newTrusted(t)
	files, f := onDisk(t, "xpm: 4\n")
	files[0].Data = []byte("xpm: 4\n# руками\n")
	m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	build := m.fork.EXPECT().Build(mock.Anything, resolved, "clinic", []byte("xpm: 4\n# база\n")).Return([]byte("# база\n"), nil).Once()
	m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Once().NotBefore(build)
	in := project.OverwriteMapFilesInput{
		WriteMapFilesInput: project.WriteMapFilesInput{ProjectID: "p1", Slug: "clinic", Source: []byte("xpm: 4\n# база\n")},
		Seen:               project.Fingerprints(files),
	}
	return tr, m, in
}

// Перезапись: файл слоя, изменённый руками, заменяется картой базы тем же путём записи, что после правки, — по
// диску, который видел показ; у папки — записанное, файлы в порядке.
func TestTrusted_OverwriteMapFiles(t *testing.T) {
	t.Parallel()
	tr, m, in := overwriteCase(t)
	in.At = time.Date(2026, 12, 2, 19, 0, 0, 0, time.UTC)
	m.fork.EXPECT().Sweep(mock.MatchedBy(pgkit.InTx), resolved, temps, in.At.Add(-time.Hour)).Return(nil).Once()
	m.fork.EXPECT().Write(mock.MatchedBy(pgkit.InTx), resolved, []project.MapFile{
		{Name: "docs/xpm/clinic/map.yaml", Data: in.Source},
		{Name: "docs/xpm/clinic/map.findings.yaml", Absent: true},
		{Name: "docs/xpm/clinic/map.md", Data: []byte("# база\n")},
	}, in.Seen).Return(nil).Once()
	m.folders.EXPECT().Update(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(f *project.MapFolder) bool {
		return f.Sync == project.SyncOK && f.WrittenAt.Equal(in.At) && f.Compare(in.Seen).Changed[0] == "docs/xpm/clinic/map.yaml"
	})).Return(nil).Once()

	require.NoError(t, tr.OverwriteMapFiles(context.Background(), in))
}

// temps — файлы записи карты clinic: их временные файлы старше часа убираются перед записью.
var temps = []string{
	"docs/xpm/clinic/map.yaml", "docs/xpm/clinic/map.comments.yaml", "docs/xpm/clinic/map.changes.yaml",
	"docs/xpm/clinic/map.findings.yaml", "docs/xpm/clinic/map.md",
}

// Файлы карты пишутся под замком папки после сверки с диском и уборки остатков оборванной записи старше часа: файл
// слоя, файл правок (без него — только файл слоя), файл находок — записей нет, файла быть не должно — и map.md,
// который собрала утилита из файла слоя; у папки — отпечатки записанного, время записи, файлы догнали базу.
func TestTrusted_WriteMapFiles(t *testing.T) {
	t.Parallel()
	source, md := []byte("xpm: 4\n# правка\n"), []byte("# правка\n")
	at := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ changes, findings []byte }{
		{changes: []byte("context: 1\n"), findings: []byte("context: 1\nfindings: []\n")}, {},
	} {
		changes := tc.changes
		tr, m := newTrusted(t)
		files, folder := onDisk(t, "xpm: 4\n")
		folder.NoteWrite()
		written := []project.MapFile{{Name: "docs/xpm/clinic/map.yaml", Data: source}}
		if changes != nil {
			written = append(written, project.MapFile{Name: "docs/xpm/clinic/map.changes.yaml", Data: changes})
		}
		written = append(written, project.MapFile{Name: "docs/xpm/clinic/map.findings.yaml", Data: tc.findings, Absent: tc.findings == nil})
		_, want := onDisk(t, "xpm: 4\n")
		want.NoteWrite()
		want.RecordWritten(project.Fingerprints(files), project.Fingerprints(written), at)
		lock := m.folders.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(folder, nil).Once()
		m.projects.EXPECT().GetByID(mock.MatchedBy(pgkit.InTx), "p1").Return(stored(resolved), nil).Once().NotBefore(lock)
		build := m.fork.EXPECT().Build(mock.MatchedBy(pgkit.InTx), resolved, "clinic", source).Return(md, nil).Once()
		read := m.fork.EXPECT().ReadMap(mock.MatchedBy(pgkit.InTx), resolved, "clinic").Return(files, nil).Once().NotBefore(build)
		sweep := m.fork.EXPECT().Sweep(mock.MatchedBy(pgkit.InTx), resolved, temps, at.Add(-time.Hour)).Return(nil).Once().NotBefore(read)
		write := m.fork.EXPECT().Write(mock.MatchedBy(pgkit.InTx), resolved, append(slices.Clone(written), project.MapFile{
			Name: "docs/xpm/clinic/map.md", Data: md,
		}), project.Fingerprints(files)).Return(nil).Once().NotBefore(sweep)
		m.folders.EXPECT().Update(mock.MatchedBy(pgkit.InTx), want).Return(nil).Once().NotBefore(write)

		ok, err := tr.WriteMapFiles(context.Background(), project.WriteMapFilesInput{
			ProjectID: "p1", Slug: "clinic", Source: source, Changes: changes, Findings: tc.findings, At: at,
		})

		require.NoError(t, err)
		require.True(t, ok, "changes file %q", changes)
	}
}

// Файлы, изменённые или пропавшие мимо приложения, не трогаются: утилита не зовётся, у папки — их состояние, ответ —
// false. Файл, который совпал с тем, что пишется, — запись, прерванная сбоем, — не изменение.
func TestTrusted_WriteMapFiles_Diverged(t *testing.T) {
	t.Parallel()
	source := []byte("xpm: 4\n# правка\n")
	for layer, sync := range map[string]project.Sync{"xpm: 4\n# руками\n": project.SyncChanged, "": project.SyncMissing} {
		tr, m := newTrusted(t)
		files, folder := onDisk(t, "xpm: 4\n")
		folder.NoteWrite()
		files[0] = project.MapFile{Name: files[0].Name, Data: []byte(layer), Absent: layer == ""}
		m.folders.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(folder, nil).Once()
		m.projects.EXPECT().GetByID(mock.MatchedBy(pgkit.InTx), "p1").Return(stored(resolved), nil).Once()
		m.fork.EXPECT().Build(mock.MatchedBy(pgkit.InTx), resolved, "clinic", source).Return([]byte("# md\n"), nil).Once()
		m.fork.EXPECT().ReadMap(mock.MatchedBy(pgkit.InTx), resolved, "clinic").Return(files, nil).Once()
		m.folders.EXPECT().Update(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(f *project.MapFolder) bool {
			return f.Sync == sync && f.WrittenAt == nil && f.Behind()
		})).Return(nil).Once()

		ok, err := tr.WriteMapFiles(context.Background(), project.WriteMapFilesInput{ProjectID: "p1", Slug: "clinic", Source: source})

		require.NoError(t, err)
		require.False(t, ok, "sync %s", sync)
	}
	tr, m := newTrusted(t)
	files, folder := onDisk(t, "xpm: 4\n")
	folder.NoteWrite()
	files[0].Data = source
	m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(folder, nil).Once()
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Once()
	m.fork.EXPECT().Sweep(mock.Anything, resolved, temps, mock.Anything).Return(nil).Once()
	m.fork.EXPECT().Build(mock.Anything, resolved, "clinic", source).Return([]byte("# правка\n"), nil).Once()
	m.fork.EXPECT().Write(mock.Anything, resolved, mock.Anything, mock.Anything).Return(nil).Once()
	m.folders.EXPECT().Update(mock.Anything, mock.MatchedBy(func(f *project.MapFolder) bool { return f.Sync == project.SyncOK })).Return(nil).Once()
	ok, err := tr.WriteMapFiles(context.Background(), project.WriteMapFilesInput{ProjectID: "p1", Slug: "clinic", Source: source})
	require.NoError(t, err)
	require.True(t, ok, "the map file written before a failure is not a change")
}

// Папки, у которых файлы отстают от базы, — из хранилища как есть.
func TestTrusted_BehindMapFolders(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	_, folder := onDisk(t, "xpm: 4\n")
	m.folders.EXPECT().ListBehind(mock.Anything).Return([]*project.MapFolder{folder}, nil).Once()

	got, err := tr.BehindMapFolders(context.Background())

	require.NoError(t, err)
	require.Equal(t, []*project.MapFolder{folder}, got)
}

// На каждом исходе своих портов метод Trusted отдаёт ровно ошибки своей строки TrustedErrors и сбои
// инфраструктуры; каждая ошибка строки достижима.
func TestTrusted_ErrorsAreDeclared(t *testing.T) {
	t.Parallel()
	infra := errors.New("db down")
	forkErrs := []error{infra, project.ErrStrategyUnavailable, project.ErrOutsideProjects, project.ErrStrategyNotFound, project.ErrUnreadableMapFile}
	loaded := project.RecordMapFolderSyncInput{ProjectID: "p1", Slug: "clinic", Outcome: project.OutcomeLoaded, Files: disk(nil), Stamp: stamp}
	newFolder := project.RecordMapFolderSyncInput{ProjectID: "p1", Slug: "clinic", Outcome: project.OutcomeNew, Access: project.AccessEditable}
	type path = errorPath
	checkErrs := append(slices.Clone(forkErrs), project.ErrFormatVersionMismatch, project.ErrLayerCheckFailed,
		project.ErrLayerUtilityFailed, project.ErrInvalidMapFolder)
	seen, earlier := stamp.At, stamp.At.Add(-time.Minute)
	writeInput := project.WriteMapFilesInput{ProjectID: "p1", Slug: "clinic", Source: []byte("xpm: 4\n")}
	gate := func(t *testing.T, layer string, folder func(f *project.MapFolder), view *time.Time) error {
		tr, m := newTrusted(t)
		files, f := onDisk(t, "xpm: 4\n")
		folder(f)
		files[0].Data = []byte(layer)
		m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
		m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
		m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Once()
		_, err := tr.BeginMapWrite(context.Background(), project.WriteMapFilesInput{ProjectID: "p1", Slug: "clinic", Source: []byte("xpm: 4\n")}, view)
		return err
	}
	calls := map[string][]path{
		"BrowseMapFolder": {
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.BrowseMapFolder(context.Background(), "p1", "clinic")
				return err
			}},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.folders.EXPECT().List(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.BrowseMapFolder(context.Background(), "p1", "clinic")
				return err
			}},
			{nil, func(t *testing.T, _ error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.folders.EXPECT().List(mock.Anything, "p1").Return([]*project.MapFolder{}, nil).Once()
				_, err := tr.BrowseMapFolder(context.Background(), "p1", "clinic")
				return err
			}},
			{[]error{infra, project.ErrStrategyUnavailable, project.ErrOutsideProjects, project.ErrStrategyNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				_, f := onDisk(t, "xpm: 4\n")
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.folders.EXPECT().List(mock.Anything, "p1").Return([]*project.MapFolder{f}, nil).Once()
				m.fork.EXPECT().ReadFolder(mock.Anything, resolved, "clinic").Return(nil, outcome).Once()
				_, err := tr.BrowseMapFolder(context.Background(), "p1", "clinic")
				return err
			}},
		},
		"BeginMapWrite": {
			{nil, func(t *testing.T, _ error) error {
				tr, _ := newTrusted(t)
				_, err := tr.BeginMapWrite(context.Background(), project.WriteMapFilesInput{ProjectID: "p1", Slug: "../etc"}, &seen)
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
				_, err := tr.BeginMapWrite(context.Background(), project.WriteMapFilesInput{ProjectID: "p1", Slug: "clinic", Source: []byte("xpm: 4\n")}, &seen)
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				_, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.BeginMapWrite(context.Background(), project.WriteMapFilesInput{ProjectID: "p1", Slug: "clinic", Source: []byte("xpm: 4\n")}, &seen)
				return err
			}},
			{nil, func(t *testing.T, _ error) error {
				tr, m := newTrusted(t)
				files, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				archived := stored(resolved)
				archived.State = project.StateArchived
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(archived, nil).Once()
				m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Once()
				_, err := tr.BeginMapWrite(context.Background(), project.WriteMapFilesInput{ProjectID: "p1", Slug: "clinic", Source: []byte("xpm: 4\n")}, &seen)
				require.ErrorIs(t, err, project.ErrProjectArchived)
				return err
			}},
			{forkErrs, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				_, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(nil, outcome).Once()
				_, err := tr.BeginMapWrite(context.Background(), project.WriteMapFilesInput{ProjectID: "p1", Slug: "clinic", Source: []byte("xpm: 4\n")}, &seen)
				return err
			}},
			{nil, func(t *testing.T, _ error) error {
				return gate(t, "xpm: 4\n", func(f *project.MapFolder) { f.Access, f.ReadOnlyReason = project.AccessReadOnly, "пример" }, &seen)
			}},
			{nil, func(t *testing.T, _ error) error {
				return gate(t, "xpm: 4\n# правка мимо приложения\n", func(*project.MapFolder) {}, &seen)
			}},
			{nil, func(t *testing.T, _ error) error { return gate(t, "xpm: 4\n", func(*project.MapFolder) {}, &earlier) }},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				files, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Once()
				m.folders.EXPECT().Update(mock.Anything, mock.Anything).Return(outcome).Once()
				_, err := tr.BeginMapWrite(context.Background(), project.WriteMapFilesInput{ProjectID: "p1", Slug: "clinic", Source: []byte("xpm: 4\n")}, &seen)
				return err
			}},
		},
		"BeginMapFilesWrite": {
			{nil, func(t *testing.T, _ error) error {
				tr, _ := newTrusted(t)
				_, err := tr.BeginMapFilesWrite(context.Background(), "p1", "../etc")
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
				_, err := tr.BeginMapFilesWrite(context.Background(), "p1", "clinic")
				return err
			}},
		},
		"WriteMapFiles": {
			{nil, func(t *testing.T, _ error) error {
				tr, _ := newTrusted(t)
				_, err := tr.WriteMapFiles(context.Background(), project.WriteMapFilesInput{ProjectID: "p1", Slug: "../etc"})
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
				_, err := tr.WriteMapFiles(context.Background(), writeInput)
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				_, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.WriteMapFiles(context.Background(), writeInput)
				return err
			}},
			{forkErrs, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				_, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().Build(mock.Anything, resolved, "clinic", writeInput.Source).Return([]byte("# md\n"), nil).Once()
				m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(nil, outcome).Once()
				_, err := tr.WriteMapFiles(context.Background(), writeInput)
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				files, f := onDisk(t, "xpm: 4\n# руками\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				files[0].Data = []byte("xpm: 4\n# ещё руками\n")
				m.fork.EXPECT().Build(mock.Anything, resolved, "clinic", writeInput.Source).Return([]byte("# md\n"), nil).Once()
				m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Once()
				m.folders.EXPECT().Update(mock.Anything, mock.Anything).Return(outcome).Once()
				_, err := tr.WriteMapFiles(context.Background(), writeInput)
				return err
			}},
			{append(slices.Clone(forkErrs), project.ErrFormatVersionMismatch, project.ErrLayerUtilityFailed, project.ErrInvalidMapFolder), func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				_, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().Build(mock.Anything, resolved, "clinic", writeInput.Source).Return(nil, outcome).Once()
				_, err := tr.WriteMapFiles(context.Background(), writeInput)
				return err
			}},
			{forkErrs, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				files, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().Build(mock.Anything, resolved, "clinic", writeInput.Source).Return([]byte("# md\n"), nil).Once()
				m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Once()
				m.fork.EXPECT().Sweep(mock.Anything, resolved, temps, mock.Anything).Return(outcome).Once()
				_, err := tr.WriteMapFiles(context.Background(), writeInput)
				return err
			}},
			{forkErrs, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				files, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().Build(mock.Anything, resolved, "clinic", writeInput.Source).Return([]byte("# md\n"), nil).Once()
				m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Once()
				m.fork.EXPECT().Sweep(mock.Anything, resolved, temps, mock.Anything).Return(nil).Once()
				m.fork.EXPECT().Write(mock.Anything, resolved, mock.Anything, mock.Anything).Return(outcome).Once()
				_, err := tr.WriteMapFiles(context.Background(), writeInput)
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				files, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().Build(mock.Anything, resolved, "clinic", writeInput.Source).Return([]byte("# md\n"), nil).Once()
				m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Once()
				m.fork.EXPECT().Sweep(mock.Anything, resolved, temps, mock.Anything).Return(nil).Once()
				m.fork.EXPECT().Write(mock.Anything, resolved, mock.Anything, mock.Anything).Return(nil).Once()
				m.folders.EXPECT().Update(mock.Anything, mock.Anything).Return(outcome).Once()
				ok, err := tr.WriteMapFiles(context.Background(), writeInput)
				require.False(t, ok, "a written folder that is not recorded is not written")
				return err
			}},
			{forkErrs, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				files, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().Build(mock.Anything, resolved, "clinic", writeInput.Source).Return([]byte("# md\n"), nil).Once()
				m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Once()
				m.fork.EXPECT().Sweep(mock.Anything, resolved, temps, mock.Anything).Return(nil).Once()
				m.fork.EXPECT().Write(mock.Anything, resolved, mock.Anything, mock.Anything).Return(project.ErrFilesChanged).Once()
				m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(nil, outcome).Once()
				_, err := tr.WriteMapFiles(context.Background(), writeInput)
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				files, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().Build(mock.Anything, resolved, "clinic", writeInput.Source).Return([]byte("# md\n"), nil).Once()
				m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Twice()
				m.fork.EXPECT().Sweep(mock.Anything, resolved, temps, mock.Anything).Return(nil).Once()
				m.fork.EXPECT().Write(mock.Anything, resolved, mock.Anything, mock.Anything).Return(project.ErrFilesChanged).Once()
				m.folders.EXPECT().Update(mock.Anything, mock.Anything).Return(outcome).Once()
				_, err := tr.WriteMapFiles(context.Background(), writeInput)
				return err
			}},
		},
		"OverwriteMapFiles": {
			{nil, func(t *testing.T, _ error) error {
				tr, _ := newTrusted(t)
				return tr.OverwriteMapFiles(context.Background(), project.OverwriteMapFilesInput{WriteMapFilesInput: project.WriteMapFilesInput{Slug: "../etc"}})
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
				return tr.OverwriteMapFiles(context.Background(), project.OverwriteMapFilesInput{WriteMapFilesInput: writeInput})
			}},
			{nil, func(t *testing.T, _ error) error {
				tr, m := newTrusted(t)
				_, f := onDisk(t, "xpm: 4\n")
				f.Access = project.AccessReadOnly
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				err := tr.OverwriteMapFiles(context.Background(), project.OverwriteMapFilesInput{WriteMapFilesInput: writeInput})
				require.ErrorIs(t, err, project.ErrReadOnly)
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				_, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				return tr.OverwriteMapFiles(context.Background(), project.OverwriteMapFilesInput{WriteMapFilesInput: writeInput})
			}},
			{nil, func(t *testing.T, _ error) error {
				tr, m := newTrusted(t)
				_, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				archived := stored(resolved)
				archived.State = project.StateArchived
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(archived, nil).Once()
				err := tr.OverwriteMapFiles(context.Background(), project.OverwriteMapFilesInput{WriteMapFilesInput: writeInput})
				require.ErrorIs(t, err, project.ErrProjectArchived)
				return err
			}},
			{forkErrs, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				_, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().Build(mock.Anything, resolved, "clinic", writeInput.Source).Return([]byte("# md\n"), nil).Once()
				m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(nil, outcome).Once()
				return tr.OverwriteMapFiles(context.Background(), project.OverwriteMapFilesInput{WriteMapFilesInput: writeInput})
			}},
			{nil, func(t *testing.T, _ error) error {
				tr, m := newTrusted(t)
				files, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().Build(mock.Anything, resolved, "clinic", writeInput.Source).Return([]byte("# md\n"), nil).Once()
				m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Once()
				err := tr.OverwriteMapFiles(context.Background(), project.OverwriteMapFilesInput{WriteMapFilesInput: writeInput})
				require.ErrorIs(t, err, project.ErrFilesChanged, "the disk is not the one of the preview")
				return err
			}},
			{forkErrs, func(t *testing.T, outcome error) error {
				tr, m, in := overwriteCase(t)
				m.fork.EXPECT().Sweep(mock.Anything, resolved, temps, mock.Anything).Return(outcome).Once()
				return tr.OverwriteMapFiles(context.Background(), in)
			}},
			{append(slices.Clone(forkErrs), project.ErrFormatVersionMismatch, project.ErrLayerUtilityFailed, project.ErrInvalidMapFolder), func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				_, f := onDisk(t, "xpm: 4\n")
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(f, nil).Once()
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().Build(mock.Anything, resolved, "clinic", writeInput.Source).Return(nil, outcome).Once()
				return tr.OverwriteMapFiles(context.Background(), project.OverwriteMapFilesInput{WriteMapFilesInput: writeInput})
			}},
			{append(slices.Clone(forkErrs), project.ErrFilesChanged), func(t *testing.T, outcome error) error {
				tr, m, in := overwriteCase(t)
				m.fork.EXPECT().Sweep(mock.Anything, resolved, temps, mock.Anything).Return(nil).Once()
				m.fork.EXPECT().Write(mock.Anything, resolved, mock.Anything, mock.Anything).Return(outcome).Once()
				return tr.OverwriteMapFiles(context.Background(), in)
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m, in := overwriteCase(t)
				m.fork.EXPECT().Sweep(mock.Anything, resolved, temps, mock.Anything).Return(nil).Once()
				m.fork.EXPECT().Write(mock.Anything, resolved, mock.Anything, mock.Anything).Return(nil).Once()
				m.folders.EXPECT().Update(mock.Anything, mock.Anything).Return(outcome).Once()
				return tr.OverwriteMapFiles(context.Background(), in)
			}},
		},
		"BehindMapFolders": {
			{[]error{infra}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.folders.EXPECT().ListBehind(mock.Anything).Return(nil, outcome).Once()
				_, err := tr.BehindMapFolders(context.Background())
				return err
			}},
		},
		"CreateMapFolder": {
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.CreateMapFolder(context.Background(), "p1", "novaya")
				return err
			}},
			{nil, func(t *testing.T, _ error) error {
				tr, m := newTrusted(t)
				archived := stored(resolved)
				archived.State = project.StateArchived
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(archived, nil).Once()
				_, err := tr.CreateMapFolder(context.Background(), "p1", "novaya")
				return err
			}},
			{nil, func(t *testing.T, _ error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				_, err := tr.CreateMapFolder(context.Background(), "p1", "Novaya")
				return err
			}},
			{[]error{infra, project.ErrNotFound, project.ErrConcurrentUpdate}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.folders.EXPECT().Insert(mock.Anything, mock.Anything).Return(outcome).Once()
				_, err := tr.CreateMapFolder(context.Background(), "p1", "novaya")
				return err
			}},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.folders.EXPECT().Insert(mock.Anything, mock.Anything).Return(nil).Once()
				m.folders.EXPECT().Update(mock.Anything, mock.Anything).Return(outcome).Once()
				_, err := tr.CreateMapFolder(context.Background(), "p1", "novaya")
				return err
			}},
		},
		"FindingsMapFolders": {
			{[]error{infra}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.folders.EXPECT().ListAll(mock.Anything).Return(nil, outcome).Once()
				_, err := tr.FindingsMapFolders(context.Background())
				return err
			}},
		},
		"MergeMapFindings": {
			{nil, func(t *testing.T, _ error) error {
				tr, _ := newTrusted(t)
				_, err := tr.MergeMapFindings(context.Background(), "p1", "../etc", nil, nil, nil)
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.MergeMapFindings(context.Background(), "p1", "clinic", nil, nil, nil)
				return err
			}},
			{
				append(slices.Clone(forkErrs), project.ErrFormatVersionMismatch, project.ErrLayerUtilityFailed, project.ErrMergeRefused),
				func(t *testing.T, outcome error) error {
					tr, m := newTrusted(t)
					m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
					m.fork.EXPECT().MergeFindings(mock.Anything, resolved, "clinic", mock.Anything, mock.Anything, mock.Anything).Return(nil, outcome).Once()
					_, err := tr.MergeMapFindings(context.Background(), "p1", "clinic", nil, nil, nil)
					return err
				},
			},
		},
		"CheckMap": {
			{nil, func(t *testing.T, _ error) error {
				tr, _ := newTrusted(t)
				_, _, err := tr.CheckMap(context.Background(), "p1", "../etc")
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				_, _, err := tr.CheckMap(context.Background(), "p1", "clinic")
				return err
			}},
			{checkErrs, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().Check(mock.Anything, resolved, "clinic").Return(nil, nil, outcome).Once()
				_, _, err := tr.CheckMap(context.Background(), "p1", "clinic")
				return err
			}},
		},
		"CheckRules": {
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.CheckRules(context.Background(), "p1")
				return err
			}},
			{[]error{infra, project.ErrStrategyUnavailable, project.ErrLayerUtilityFailed}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().Rules(mock.Anything, resolved).Return(nil, outcome).Once()
				_, err := tr.CheckRules(context.Background(), "p1")
				return err
			}},
		},
		"CheckMapEdit": {
			{nil, func(t *testing.T, _ error) error {
				tr, _ := newTrusted(t)
				_, err := tr.CheckMapEdit(context.Background(), "p1", "../etc", nil, nil)
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.CheckMapEdit(context.Background(), "p1", "clinic", nil, nil)
				return err
			}},
			{checkErrs, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().CheckEdit(mock.Anything, resolved, "clinic", mock.Anything).Return(nil, outcome).Once()
				_, err := tr.CheckMapEdit(context.Background(), "p1", "clinic", nil, nil)
				return err
			}},
		},
		"ListMapFolders": {
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.ListMapFolders(context.Background(), "p1")
				return err
			}},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.folders.EXPECT().List(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.ListMapFolders(context.Background(), "p1")
				return err
			}},
		},
		"ListMaps": {
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.ListMaps(context.Background(), "p1")
				return err
			}},
			{forkErrs, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().Maps(mock.Anything, resolved).Return(nil, outcome).Once()
				_, err := tr.ListMaps(context.Background(), "p1")
				return err
			}},
		},
		"ReadMap": {
			{nil, func(t *testing.T, _ error) error {
				tr, _ := newTrusted(t)
				_, err := tr.ReadMap(context.Background(), "p1", "../etc")
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.ReadMap(context.Background(), "p1", "clinic")
				return err
			}},
			{forkErrs, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(nil, outcome).Once()
				_, err := tr.ReadMap(context.Background(), "p1", "clinic")
				return err
			}},
		},
		"RecordMapFolderSync": {
			{nil, func(t *testing.T, _ error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				unknown := newFolder
				unknown.Outcome = "removed"
				_, err := tr.RecordMapFolderSync(context.Background(), unknown)
				return err
			}},
			{nil, func(t *testing.T, _ error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				bad := newFolder
				bad.Slug = "Clinic"
				_, err := tr.RecordMapFolderSync(context.Background(), bad)
				return err
			}},
			{[]error{infra, project.ErrNotFound, project.ErrConcurrentUpdate}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.folders.EXPECT().Insert(mock.Anything, mock.Anything).Return(outcome).Once()
				_, err := tr.RecordMapFolderSync(context.Background(), newFolder)
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
				_, err := tr.RecordMapFolderSync(context.Background(), loaded)
				return err
			}},
			{nil, func(t *testing.T, _ error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(loadedFolder(t), nil).Once()
				bad := loaded
				bad.Stamp.By = ""
				_, err := tr.RecordMapFolderSync(context.Background(), bad)
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(loadedFolder(t), nil).Once()
				m.folders.EXPECT().Update(mock.Anything, mock.Anything).Return(outcome).Once()
				_, err := tr.RecordMapFolderSync(context.Background(), loaded)
				return err
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, outcome).Once()
				_, err := tr.RecordMapFolderSync(context.Background(), newFolder)
				return err
			}},
			{nil, func(t *testing.T, _ error) error {
				tr, m := newTrusted(t)
				archived := stored(resolved)
				archived.State = project.StateArchived
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(archived, nil).Once()
				_, err := tr.RecordMapFolderSync(context.Background(), loaded)
				require.ErrorIs(t, err, project.ErrProjectArchived)
				return err
			}},
		},
	}
	maps.Copy(calls, builtinPaths(infra, forkErrs))
	var methods []string
	for m := range reflect.TypeFor[*project.Trusted]().Methods() {
		methods = append(methods, m.Name)
	}
	require.Equal(t, methods, slices.Sorted(maps.Keys(project.TrustedErrors)), "every method of Trusted has its line in TrustedErrors")
	require.Equal(t, methods, slices.Sorted(maps.Keys(calls)), "every method of Trusted has its outcomes here")
	for name, paths := range calls {
		var produced []error
		for _, p := range paths {
			for _, outcome := range append([]error{nil}, p.outcomes...)[min(len(p.outcomes), 1):] {
				err := p.call(t, outcome)
				require.Error(t, err, "%s: outcome %v", name, outcome)
				if errors.Is(err, infra) {
					require.Equal(t, infra, outcome, "%s: an infrastructure failure comes from the port", name)
					continue
				}
				i := slices.IndexFunc(project.TrustedErrors[name], func(e error) bool { return errors.Is(err, e) })
				require.NotEqual(t, -1, i, "%v is not in TrustedErrors[%q]", err, name)
				produced = append(produced, project.TrustedErrors[name][i])
			}
		}
		for _, listed := range project.TrustedErrors[name] {
			require.Contains(t, produced, listed, "TrustedErrors[%q] lists %v, which the method never returns", name, listed)
		}
	}
}

// Файл сохранили мимо приложения, пока собирался map.md: запись его не затирает — ничего не переименовано, у папки —
// новое состояние диска, ответ — не записано; перезапись по тому же отказу — «диск не тот, что в показе».
func TestTrusted_WriteMapFiles_ChangedDuringBuild(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	files, folder := onDisk(t, "xpm: 4\n")
	folder.NoteWrite()
	agent := slices.Clone(files)
	agent[0] = project.MapFile{Name: files[0].Name, Data: []byte("xpm: 4\n# агент\n")}
	m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(folder, nil).Once()
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	m.fork.EXPECT().Build(mock.Anything, resolved, "clinic", writeInputSource).Return([]byte("# md\n"), nil).Once()
	first := m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Once()
	m.fork.EXPECT().Sweep(mock.Anything, resolved, temps, mock.Anything).Return(nil).Once()
	write := m.fork.EXPECT().Write(mock.Anything, resolved, mock.Anything, project.Fingerprints(files)).Return(project.ErrFilesChanged).Once().NotBefore(first)
	m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(agent, nil).Once().NotBefore(write)
	m.folders.EXPECT().Update(mock.Anything, mock.MatchedBy(func(f *project.MapFolder) bool {
		return f.Sync == project.SyncChanged && f.WrittenAt == nil && f.Behind()
	})).Return(nil).Once()

	ok, err := tr.WriteMapFiles(context.Background(), project.WriteMapFilesInput{ProjectID: "p1", Slug: "clinic", Source: writeInputSource})

	require.NoError(t, err)
	require.False(t, ok, "the file saved during the build is not overwritten")

	tr, m, in := overwriteCase(t)
	m.fork.EXPECT().Sweep(mock.Anything, resolved, temps, mock.Anything).Return(nil).Once()
	m.fork.EXPECT().Write(mock.Anything, resolved, mock.Anything, in.Seen).Return(project.ErrFilesChanged).Once()
	require.ErrorIs(t, tr.OverwriteMapFiles(context.Background(), in), project.ErrFilesChanged)
}

// writeInputSource — файл слоя из базы для записи файлов карты.
var writeInputSource = []byte("xpm: 4\n# правка\n")

// commitFails — транзакция pgtest.Identity, чей коммит отказал после fn.
type commitFails struct{ pgtest.Identity }

var errCommit = errors.New("commit failed")

func (c commitFails) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return errors.Join(c.Identity.WithTx(ctx, fn), errCommit)
}

// Коммит записи не прошёл: папка не запомнила записанные файлы — ответ «не записано» с ошибкой коммита.
func TestTrusted_WriteMapFiles_CommitFails(t *testing.T) {
	t.Parallel()
	m := trustedMocks{mocks.NewMockProjectRepository(t), mocks.NewMockMapFolderRepository(t), mocks.NewMockStrategyFork(t)}
	tr := project.NewTrusted(project.TrustedDeps{Projects: m.projects, Folders: m.folders, Fork: m.fork, Tx: commitFails{}})
	files, folder := onDisk(t, "xpm: 4\n")
	folder.NoteWrite()
	m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(folder, nil).Once()
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	m.fork.EXPECT().Build(mock.Anything, resolved, "clinic", writeInputSource).Return([]byte("# md\n"), nil).Once()
	m.fork.EXPECT().ReadMap(mock.Anything, resolved, "clinic").Return(files, nil).Once()
	m.fork.EXPECT().Sweep(mock.Anything, resolved, temps, mock.Anything).Return(nil).Once()
	m.fork.EXPECT().Write(mock.Anything, resolved, mock.Anything, project.Fingerprints(files)).Return(nil).Once()
	m.folders.EXPECT().Update(mock.Anything, mock.MatchedBy(func(f *project.MapFolder) bool { return f.Sync == project.SyncOK })).Return(nil).Once()

	ok, err := tr.WriteMapFiles(context.Background(), project.WriteMapFilesInput{ProjectID: "p1", Slug: "clinic", Source: writeInputSource})

	require.ErrorIs(t, err, errCommit)
	require.False(t, ok, "files whose record did not commit are not written")
}

// Папка новой карты: правится, файлы отстают от базы — счётчик записей вырос, их пишет запись после транзакции.
func TestTrusted_CreateMapFolder(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
	inserted := m.folders.EXPECT().Insert(mock.Anything, mock.MatchedBy(func(f *project.MapFolder) bool {
		return f.Slug == "novaya" && f.Access == project.AccessEditable && f.Revision == 0
	})).Run(func(_ context.Context, f *project.MapFolder) { f.ID = "f1" }).Return(nil).Once()
	m.folders.EXPECT().Update(mock.Anything, mock.MatchedBy(func(f *project.MapFolder) bool {
		return f.ID == "f1" && f.Revision == 1 && f.Sync == project.SyncBehind
	})).Return(nil).Once().NotBefore(inserted)

	f, err := tr.CreateMapFolder(context.Background(), "p1", "novaya")

	require.NoError(t, err)
	require.True(t, f.Behind(), "the files of the new map are behind the base")
}
