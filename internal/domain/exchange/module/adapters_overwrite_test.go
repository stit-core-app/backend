package module

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal/infra/changesfile"
	journalmocks "git.stit.tech/stit-core-app/backend/internal/domain/journal/mocks"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/pgtest"
)

// Файлы диска — с отпечатками project; перезапись получает отпечатки показа и пишет в транзакции вызывающего, а диск
// не тот, что в показе, — ErrPreviewStale, а не «файлы изменены».
func TestProjectAdapter_Overwrite(t *testing.T) {
	t.Parallel()
	a, m := newProjectPorts(t)
	at := time.Date(2026, 12, 2, 19, 0, 0, 0, time.UTC)
	source := []byte("xpm: 4\n# база\n")
	disk := []project.MapFile{{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n# руками\n")}, {Name: "docs/xpm/clinic/map.changes.yaml", Absent: true}}
	prints := project.Fingerprints(disk)
	folder := &project.MapFolder{ProjectID: "p1", Slug: "clinic", Access: project.AccessEditable, Sync: project.SyncChanged}
	ctx := pgkit.WithTestTx(context.Background())
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(acme, nil).Times(3)
	m.fork.EXPECT().ReadMap(mock.Anything, "/projects/acme", "clinic").Return(disk, nil).Times(3)
	m.folders.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(folder, nil).Twice()
	m.fork.EXPECT().Sweep(mock.MatchedBy(pgkit.InTx), "/projects/acme", mock.Anything, at.Add(-time.Hour)).Return(nil).Once()
	m.fork.EXPECT().Build(mock.MatchedBy(pgkit.InTx), "/projects/acme", "clinic", source).Return([]byte("# база\n"), nil).Twice()
	m.fork.EXPECT().Write(mock.MatchedBy(pgkit.InTx), "/projects/acme", mock.Anything, prints).Return(nil).Once()
	m.folders.EXPECT().Update(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(f *project.MapFolder) bool {
		return f.WrittenAt.Equal(at) && f.Sync == project.SyncOK
	})).Return(nil).Once()

	files, err := a.Files(ctx, "p1", "clinic")
	require.NoError(t, err)
	require.Equal(t, []exchange.DiskFile{
		{File: exchange.File{Name: disk[0].Name, Data: disk[0].Data}, SHA256: prints[0].SHA256},
		{File: exchange.File{Name: disk[1].Name, Absent: true}},
	}, files)
	seen := []exchange.Fingerprint{{Name: files[0].Name, SHA256: files[0].SHA256}, {Name: files[1].Name}}
	require.NoError(t, a.OverwriteFiles(ctx, "p1", "clinic", exchange.MapExport{Source: source}, seen, at))
	require.ErrorIs(t, a.OverwriteFiles(ctx, "p1", "clinic", exchange.MapExport{Source: source}, seen[:1], at), exchange.ErrPreviewStale)
}

// Ошибки ReadMap и OverwriteMapFiles до exchange не доходят; slug не по образцу — «карты нет».
func TestProjectAdapter_OverwriteErrors(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"ReadMap", "OverwriteMapFiles"} {
		for _, err := range project.TrustedErrors[method] {
			require.NotErrorIs(t, mapWriteErr(err), err, "%s: %v reaches exchange", method, err)
		}
	}
	a, _ := newProjectPorts(t)
	_, err := a.Files(context.Background(), "p1", "Clinic!")
	require.ErrorIs(t, err, exchange.ErrMapNotFound)
	require.ErrorIs(t, a.OverwriteFiles(context.Background(), "p1", "Clinic!", exchange.MapExport{}, nil, time.Time{}), exchange.ErrMapNotFound)
}

// Правки журнала базы и файла правок — по порядку, полями journal; файл не разобрать — ErrInvalidMapFiles, журнала в
// базе нет — «карты нет».
func TestJournalsAdapter_Changes(t *testing.T) {
	t.Parallel()
	repo := journalmocks.NewMockJournalRepository(t)
	a := newJournalsAdapter(journal.NewTrusted(journal.TrustedDeps{Journals: repo, Codec: changesfile.New(), Tx: pgtest.Identity{}}))
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&journal.Journal{Slug: "clinic", Changes: []journal.Change{
		{N: 1, At: "2026-11-29T14:05:00+03:00", By: "агент", Action: "rename", Refs: []string{"xpm:point:clinic/1"}, Items: []journal.Item{
			{Ref: "xpm:point:clinic/1", Field: "name", Op: journal.OpChange, Before: []byte(`"a"`), After: []byte(`"b"`)},
		}},
	}}, nil).Once()
	file := []byte("context: 1\nmap: xpm:map:clinic\nchanges:\n  - n: 1\n    at: \"2026-11-29T14:05:00+03:00\"\n    by: агент\n" +
		"    action: rename\n    items:\n      - {ref: \"xpm:point:clinic/1\", field: name, op: изменение, before: a, after: b}\n" +
		"    state: допущение\n")

	base, err := a.Changes(context.Background(), "p1", "clinic")
	require.NoError(t, err)
	inFile, err := a.FileJournal(context.Background(), "p1", "clinic", file)
	require.NoError(t, err)

	require.Equal(t, []exchange.Change{
		{N: 1, At: "2026-11-29T14:05:00+03:00", By: "агент", Action: "rename", Refs: []string{"xpm:point:clinic/1"}},
	}, base)
	require.Equal(t, []any{1, "2026-11-29T14:05:00+03:00", "агент", "rename", "допущение"},
		[]any{inFile.Changes[0].N, inFile.Changes[0].At, inFile.Changes[0].By, inFile.Changes[0].Action, inFile.Changes[0].State})
	_, err = a.FileJournal(context.Background(), "p1", "clinic", []byte("context: [\n"))
	require.ErrorIs(t, err, exchange.ErrInvalidMapFiles)
	failure := errors.New("db down")
	for outcome, want := range map[error]error{journal.ErrNotFound: exchange.ErrMapNotFound, failure: failure} {
		repo := journalmocks.NewMockJournalRepository(t)
		a := newJournalsAdapter(journal.NewTrusted(journal.TrustedDeps{Journals: repo, Codec: changesfile.New(), Tx: pgtest.Identity{}}))
		repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
		_, err := a.Changes(context.Background(), "p1", "clinic")
		require.ErrorIs(t, err, want)
	}
}
