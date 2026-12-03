package exchange_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

var modified = time.Date(2026, 11, 29, 14, 5, 0, 0, time.UTC)

// browsed — файлы папки карты clinic для показа: файл слоя и файл правок записаны кабинетом, map.md — без отпечатка,
// комментариев нет, метки — ссылка, находки — не UTF-8, подготовку изменили мимо кабинета, учёт встреч пишет агент.
func browsed(behind bool) *exchange.FolderFiles {
	file := func(name, data string, tracked, changed bool) exchange.BrowseFile {
		return exchange.BrowseFile{
			DiskFile: exchange.DiskFile{File: exchange.File{Name: name, Data: []byte(data)}, SHA256: "sha-" + data},
			ModTime:  modified, Tracked: tracked, Changed: changed,
		}
	}
	absent := func(name string) exchange.BrowseFile {
		return exchange.BrowseFile{DiskFile: exchange.DiskFile{File: exchange.File{Name: name, Absent: true}}, Tracked: true}
	}
	state := ".claude/skills/entrypoint/state/xpm/clinic/"
	return &exchange.FolderFiles{Folder: clinicFolder, Behind: behind, Root: "/projects/acme", Files: []exchange.BrowseFile{
		file("docs/xpm/clinic/map.yaml", "xpm: 4\n", true, false),
		file("docs/xpm/clinic/map.md", "# Карта\n", false, false),
		absent("docs/xpm/clinic/map.comments.yaml"),
		file("docs/xpm/clinic/map.changes.yaml", "context: 1\n", true, false),
		{DiskFile: exchange.DiskFile{File: exchange.File{Name: "docs/xpm/clinic/map.marks.yaml"}}, Unreadable: true, Tracked: true, Changed: true},
		file("docs/xpm/clinic/map.findings.yaml", "\xff", true, true),
		file(state+"prep.yaml", "prep: 1\n", true, true),
		file(state+"transcripts.yaml", "meetings: []\n", true, false),
	}}
}

func info(name, path, role, writer, state string, size int) exchange.MapFileInfo {
	out := exchange.MapFileInfo{Name: name, Path: path, Role: role, Writer: writer, State: state}
	if size >= 0 {
		n, at := int64(size), modified
		out.Exists, out.Size, out.Modified, out.SHA256 = true, &n, &at, "sha-"
	}
	return out
}

// Дерево — папки по порядку файлов: файлы слоя карты, затем подготовка; у файла — роль, кто пишет, размер, время
// изменения и состояние записи.
func TestListMapFiles(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}, clinicFolder}, nil).Once()
	m.folders.EXPECT().Browse(mock.Anything, "p1", "clinic").Return(browsed(false), nil).Once()
	m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).
		Return(map[string]exchange.MapHead{"clinic": {Name: "Запись к врачу"}}, nil).Once()

	view, err := uc.ListMapFiles(identitytest.Admin("a1"), "p1", "clinic")

	require.NoError(t, err)
	layer, state := "docs/xpm/clinic/", ".claude/skills/entrypoint/state/xpm/clinic/"
	files := []exchange.MapFileInfo{
		info("map.yaml", layer+"map.yaml", "map", exchange.WriterApp, exchange.FileWritten, 7),
		info("map.md", layer+"map.md", "map-text", exchange.WriterAppBuild, exchange.FileUnchecked, len("# Карта\n")),
		info("map.comments.yaml", layer+"map.comments.yaml", "comments", exchange.WriterAgent, exchange.FileMissing, -1),
		info("map.changes.yaml", layer+"map.changes.yaml", "changes", exchange.WriterApp, exchange.FileWritten, 11),
		{
			Name: "map.marks.yaml", Path: layer + "map.marks.yaml", Role: "marks", Writer: exchange.WriterAgent, Exists: true,
			State: exchange.FileUnreadable,
		},
		info("map.findings.yaml", layer+"map.findings.yaml", "findings", exchange.WriterFindings, exchange.FileUnreadable, 1),
		info("prep.yaml", state+"prep.yaml", "prep", exchange.WriterAgent, exchange.FileChanged, 8),
		info("transcripts.yaml", state+"transcripts.yaml", "transcripts", exchange.WriterAgent, exchange.FileOutside, 13),
	}
	for i := range files {
		if files[i].Exists {
			files[i].SHA256 = browsed(false).Files[i].SHA256
		}
	}
	require.Equal(t, &exchange.MapFilesView{
		Slug: "clinic", Name: "Запись к врачу", Root: "/projects/acme", Folder: clinicFolder,
		Groups: []exchange.FileGroup{{ID: exchange.GroupMap, Files: files[:6]}, {ID: exchange.GroupPrep, Files: files[6:]}},
	}, view)
}

// База впереди файлов: файлы, которые пишет кабинет, ждут записи, остальные — как есть.
func TestListMapFiles_Behind(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
	m.folders.EXPECT().Browse(mock.Anything, "p1", "clinic").Return(browsed(true), nil).Once()
	m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).Return(map[string]exchange.MapHead{}, nil).Once()

	view, err := uc.ListMapFiles(identitytest.Admin("a1"), "p1", "clinic")

	require.NoError(t, err)
	var states []string
	for _, g := range view.Groups {
		for _, f := range g.Files {
			states = append(states, f.State)
		}
	}
	require.Equal(t, []string{
		exchange.FileBehind, exchange.FileUnchecked, exchange.FileMissing, exchange.FileBehind, exchange.FileUnreadable,
		exchange.FileUnreadable, exchange.FileChanged, exchange.FileOutside,
	}, states)
}

// Файл находок пишет кабинет: он записан, а когда база впереди — ждёт записи, как файлы правок, а не «пишет не кабинет».
func TestListMapFiles_Findings(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		behind bool
		want   string
	}{{false, exchange.FileWritten}, {true, exchange.FileBehind}} {
		uc, m := newUC(t)
		files := browsed(tc.behind)
		files.Files[5] = exchange.BrowseFile{
			DiskFile: exchange.DiskFile{File: exchange.File{Name: "docs/xpm/clinic/map.findings.yaml", Data: []byte("context: 1\n")}},
			ModTime:  modified, Tracked: true,
		}
		m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
		m.folders.EXPECT().Browse(mock.Anything, "p1", "clinic").Return(files, nil).Once()
		m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).Return(map[string]exchange.MapHead{}, nil).Once()

		view, err := uc.ListMapFiles(identitytest.Admin("a1"), "p1", "clinic")

		require.NoError(t, err)
		findings := view.Groups[0].Files[5]
		require.Equal(t, []string{"map.findings.yaml", exchange.WriterFindings, tc.want},
			[]string{findings.Name, findings.Writer, findings.State}, "behind: %v", tc.behind)
	}
}

// Файл текстом — сведения, как в дереве, и содержимое.
func TestGetMapFile(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
	m.folders.EXPECT().Browse(mock.Anything, "p1", "clinic").Return(browsed(false), nil).Once()

	file, err := uc.GetMapFile(identitytest.Admin("a1"), "p1", "clinic", "map.changes.yaml")

	require.NoError(t, err)
	want := info("map.changes.yaml", "docs/xpm/clinic/map.changes.yaml", "changes", exchange.WriterApp, exchange.FileWritten, 11)
	want.SHA256 = "sha-context: 1\n"
	require.Equal(t, &exchange.MapFileContent{MapFileInfo: want, Text: "context: 1\n"}, file)
}

// Отказы файла: имени нет среди файлов папки — до чтения, файла нет на диске или его нет в ответе порта, не UTF-8.
func TestGetMapFile_Refused(t *testing.T) {
	t.Parallel()
	notText := browsed(false)
	notText.Files[0].Data = []byte{0xff, 0xfe}
	short := browsed(false)
	short.Files = short.Files[:1]
	tests := []struct {
		name  string
		file  string
		files *exchange.FolderFiles
		want  error
	}{
		{"absent", "map.comments.yaml", browsed(false), exchange.ErrFileNotFound},
		{"a link", "map.marks.yaml", browsed(false), exchange.ErrUnreadableFile},
		{"not in the folder read", "map.md", short, exchange.ErrFileNotFound},
		{"not UTF-8", "map.yaml", notText, exchange.ErrUnreadableFile},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
			m.folders.EXPECT().Browse(mock.Anything, "p1", "clinic").Return(tc.files, nil).Once()
			_, err := uc.GetMapFile(identitytest.Admin("a1"), "p1", "clinic", tc.file)
			require.ErrorIs(t, err, tc.want)
		})
	}
	uc, _ := newUC(t)
	for _, name := range []string{"map.json", "../map.yaml", "clinic/map.yaml"} {
		_, err := uc.GetMapFile(identitytest.Admin("a1"), "p1", "clinic", name)
		require.ErrorIs(t, err, exchange.ErrFileNotFound, name)
	}
}

// Не админ — отказ до портов; нет проекта, карты или форка и сбой — ошибка, как у карты.
func TestBrowseMapFiles_Refused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	tests := []struct {
		name    string
		ctx     context.Context
		arrange func(m ucMocks)
		want    error
	}{
		{"client", identitytest.Client("c1"), func(ucMocks) {}, &policy.ForbiddenError{}},
		{"anonymous", context.Background(), func(ucMocks) {}, &policy.ForbiddenError{}},
		{"no project", identitytest.Admin("a1"), func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return(nil, exchange.ErrNotFound).Once()
		}, exchange.ErrNotFound},
		{"no map", identitytest.Admin("a1"), func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}}, nil).Once()
		}, exchange.ErrMapNotFound},
		{"no fork", identitytest.Admin("a1"), func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
			m.folders.EXPECT().Browse(mock.Anything, "p1", "clinic").Return(nil, exchange.ErrStrategyUnavailable).Once()
		}, exchange.ErrStrategyUnavailable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, call := range []func(uc *exchange.Usecase) error{
				func(uc *exchange.Usecase) error {
					_, err := uc.ListMapFiles(tc.ctx, "p1", "clinic")
					return err
				},
				func(uc *exchange.Usecase) error {
					_, err := uc.GetMapFile(tc.ctx, "p1", "clinic", "map.yaml")
					return err
				},
			} {
				uc, m := newUC(t)
				tc.arrange(m)
				err := call(uc)
				var forbidden *policy.ForbiddenError
				if errors.As(tc.want, &forbidden) {
					require.ErrorAs(t, err, &forbidden)
					continue
				}
				require.ErrorIs(t, err, tc.want)
			}
		})
	}
	uc, m := newUC(t)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
	m.folders.EXPECT().Browse(mock.Anything, "p1", "clinic").Return(browsed(false), nil).Once()
	m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).Return(nil, failure).Once()
	_, err := uc.ListMapFiles(identitytest.Admin("a1"), "p1", "clinic")
	require.ErrorIs(t, err, failure)
}
