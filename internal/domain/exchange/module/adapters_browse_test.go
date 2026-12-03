package module

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

// Файлы папки для показа — в типах exchange: папка со сверкой с диском (непрочитанный файл — изменение), «база
// впереди» и у файлов — отпечаток, время изменения, отметка непрочитанного и сверка; ctx вызывающего доходит до Trusted.
func TestProjectAdapter_Browse(t *testing.T) {
	t.Parallel()
	a, m := newProjectPorts(t)
	at := time.Date(2026, 11, 29, 14, 5, 0, 0, time.UTC)
	layer := project.MapFile{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}
	written := &project.MapFolder{
		ProjectID: "p1", Slug: "clinic", Access: project.AccessEditable, Files: project.Fingerprints([]project.MapFile{layer}),
		Revision: 2, WrittenRevision: 1, Sync: project.SyncBehind, WrittenAt: &at,
	}
	files := []project.FolderFile{
		{MapFile: layer, ModTime: at},
		{MapFile: project.MapFile{Name: "docs/xpm/clinic/map.md", Absent: true}},
		{MapFile: project.MapFile{Name: "docs/xpm/clinic/map.comments.yaml"}, Unreadable: true},
	}
	ctx := pgkit.WithTestTx(context.Background())
	caller := mock.MatchedBy(pgkit.InTx)
	m.projects.EXPECT().GetByID(caller, "p1").Return(acme, nil).Once()
	m.folders.EXPECT().List(caller, "p1").Return([]*project.MapFolder{written}, nil).Once()
	m.fork.EXPECT().ReadFolder(caller, "/projects/acme", "clinic").Return(files, nil).Once()
	m.fork.EXPECT().WriteAccess(caller, "/projects/acme", "clinic").Return(project.FilesWriteClosed).Once()

	got, err := a.Browse(ctx, "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, &exchange.FolderFiles{
		Folder: exchange.Folder{Slug: "clinic", Access: "editable", Sync: "changed", WrittenAt: &at, FilesWrite: "closed", WrittenRevision: 1},
		Behind: true, Root: "/projects/acme",
		Files: []exchange.BrowseFile{
			{
				DiskFile: exchange.DiskFile{File: exchange.File{Name: layer.Name, Data: layer.Data}, SHA256: written.Files[0].SHA256},
				ModTime:  at, Tracked: true,
			},
			{DiskFile: exchange.DiskFile{File: exchange.File{Name: "docs/xpm/clinic/map.md", Absent: true}}},
			{
				DiskFile:   exchange.DiskFile{File: exchange.File{Name: "docs/xpm/clinic/map.comments.yaml"}},
				Unreadable: true, Tracked: true, Changed: true,
			},
		},
	}, got)
}

// Каждая ошибка BrowseMapFolder — свой sentinel exchange: нет проекта или папки — нет карты; сбой — как есть.
func TestProjectAdapter_BrowseErrors(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	for _, outcome := range append(slices.Clone(project.TrustedErrors["BrowseMapFolder"]), failure) {
		a, m := newProjectPorts(t)
		m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(acme, nil).Once()
		m.folders.EXPECT().List(mock.Anything, "p1").Return([]*project.MapFolder{{Slug: "clinic"}}, nil).Once()
		m.fork.EXPECT().ReadFolder(mock.Anything, "/projects/acme", "clinic").Return(nil, outcome).Once()

		_, err := a.Browse(context.Background(), "p1", "clinic")

		require.Error(t, err)
		if !errors.Is(outcome, failure) {
			require.NotErrorIs(t, err, outcome, "%v reaches exchange", outcome)
		}
	}
	a, m := newProjectPorts(t)
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(acme, nil).Times(2)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]*project.MapFolder{{Slug: "clinic"}}, nil).Once()
	m.fork.EXPECT().ReadFolder(mock.Anything, "/projects/acme", "clinic").Return(nil, failure).Once()
	_, err := a.Browse(context.Background(), "p1", "clinic")
	require.ErrorIs(t, err, failure)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]*project.MapFolder{}, nil).Once()
	_, err = a.Browse(context.Background(), "p1", "clinic")
	require.ErrorIs(t, err, exchange.ErrMapNotFound)
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, project.ErrStrategyUnavailable).Once()
	_, err = a.Browse(context.Background(), "p1", "clinic")
	require.ErrorIs(t, err, exchange.ErrStrategyUnavailable)
}
