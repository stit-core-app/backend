package module

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal/infra/changesfile"
	journalmocks "git.stit.tech/stit-core-app/backend/internal/domain/journal/mocks"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/mapfile"
	xpmmocks "git.stit.tech/stit-core-app/backend/internal/domain/xpm/mocks"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/pgtest"
)

// Загруженные файлы — отпечатками у папки вместе с новой отметкой загрузки, в транзакции вызывающего; сбой — своим
// sentinel'ом exchange.
func TestProjectAdapter_Reload(t *testing.T) {
	t.Parallel()
	a, m := newProjectPorts(t)
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	files := []exchange.File{{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}, {Name: "docs/xpm/clinic/map.changes.yaml", Absent: true}}
	folder := &project.MapFolder{ProjectID: "p1", Slug: "clinic", Access: project.AccessEditable, Sync: project.SyncChanged, Revision: 3}
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(acme, nil).Twice()
	m.folders.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(folder, nil).Once()
	m.folders.EXPECT().Update(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(f *project.MapFolder) bool {
		return *f.Loaded == project.LoadStamp{By: "Аналитик", At: at} && f.Sync == project.SyncOK && f.WrittenRevision == 3 &&
			slices.Equal(f.Files, project.Fingerprints([]project.MapFile{
				{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}, {Name: "docs/xpm/clinic/map.changes.yaml", Absent: true},
			}))
	})).Return(nil).Once()
	m.folders.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(folder, nil).Once()
	m.folders.EXPECT().Update(mock.Anything, mock.Anything).Return(project.ErrConcurrentUpdate).Once()

	require.NoError(t, a.Reload(pgkit.WithTestTx(context.Background()), "p1", "clinic", files, exchange.Stamp{By: "Аналитик", At: at}))
	require.ErrorIs(t, a.Reload(context.Background(), "p1", "clinic", files, exchange.Stamp{By: "Аналитик", At: at}), exchange.ErrFilesChanged)
}

// Журнал файла правок: правки по порядку, элементы действующих правок — без удаления в неразобранной правке агента — и
// элементы неразобранных; файл не разобрать — ErrInvalidMapFiles.
func TestJournalsAdapter_FileJournal(t *testing.T) {
	t.Parallel()
	a := newJournalsAdapter(journal.NewTrusted(journal.TrustedDeps{
		Journals: journalmocks.NewMockJournalRepository(t), Codec: changesfile.New(), Tx: pgtest.Identity{},
	}))
	file := []byte("context: 1\nmap: xpm:map:clinic\nchanges:\n" +
		"  - n: 1\n    at: \"2026-11-29T14:05:00+03:00\"\n    by: Аналитик\n    action: rename\n    items:\n" +
		"      - {ref: \"xpm:point:clinic/1\", field: name, op: изменение, before: a, after: b}\n" +
		"  - n: 2\n    at: \"2026-11-29T15:00:00+03:00\"\n    by: агент\n    action: remove\n    items:\n" +
		"      - {ref: \"xpm:point:clinic/2\", op: удаление, before: {id: \"2\", type: point}}\n    state: допущение\n")

	got, err := a.FileJournal(context.Background(), "p1", "clinic", file)

	require.NoError(t, err)
	require.Equal(t, []exchange.Change{
		{N: 1, At: "2026-11-29T14:05:00+03:00", By: "Аналитик", Action: "rename", Refs: []string{"xpm:point:clinic/1"}},
		{N: 2, At: "2026-11-29T15:00:00+03:00", By: "агент", Action: "remove", State: "допущение", Refs: []string{"xpm:point:clinic/2"}},
	}, got.Changes)
	require.Equal(t, []exchange.ChangeItem{
		{Ref: "xpm:point:clinic/1", Field: "name", Op: "изменение", Before: json.RawMessage(`"a"`), After: json.RawMessage(`"b"`)},
	}, got.Items, "the pending removal does not act")
	require.Equal(t, []exchange.ChangeItem{
		{Ref: "xpm:point:clinic/2", Op: "удаление", Before: json.RawMessage(`{"id":"2","type":"point"}`)},
	}, got.Pending)
	_, err = a.FileJournal(context.Background(), "p1", "clinic", []byte("context: [\n"))
	require.ErrorIs(t, err, exchange.ErrInvalidMapFiles)
}

// Перенос и потери загрузки через xpm.Trusted на настоящем разборе — в типах exchange; ошибки LoadDiff до exchange не
// доходят.
func TestMapsAdapter_LoadDiff(t *testing.T) {
	t.Parallel()
	a := newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Maps: xpmmocks.NewMockMapRepository(t), Codec: mapfile.New()}))
	base := []byte("xpm: 4\nmap: {name: Карта, status: draft}\nlanes:\n  - {id: patient, name: Пациент}\n  - {id: clinic, name: Клиника}\n")
	file := []byte("xpm: 4\nmap: {name: Карта, status: draft}\nlanes:\n  - {id: patient, name: Пациент новый}\n")
	journal := []exchange.ChangeItem{{Ref: "xpm:lane:clinic/patient", Op: "добавление", After: json.RawMessage(`{"id":"patient","name":"Пациент"}`)}}

	got, err := a.LoadDiff(context.Background(), "clinic", base, file, journal)

	require.NoError(t, err)
	require.Equal(t, []exchange.ChangeItem{
		{Ref: "xpm:map:clinic", Op: "добавление", After: json.RawMessage(`{"name":"Карта","status":"draft"}`)},
		{Ref: "xpm:lane:clinic/patient", Field: "name", Op: "изменение", Before: json.RawMessage(`"Пациент"`), After: json.RawMessage(`"Пациент новый"`)},
	}, got.Transfer)
	require.Equal(t, []exchange.ChangeItem{
		{Ref: "xpm:lane:clinic/clinic", Op: "удаление", Before: json.RawMessage(`{"id":"clinic","name":"Клиника"}`)},
	}, got.Losses)

	for _, err := range xpm.TrustedErrors["LoadDiff"] {
		require.ErrorIs(t, mapXPMErr(err), exchange.ErrInvalidMapFiles)
		require.NotErrorIs(t, mapXPMErr(err), err, "%v reaches exchange", err)
	}
	_, err = a.LoadDiff(context.Background(), "clinic", base, []byte("map: [\n"), journal)
	require.ErrorIs(t, err, exchange.ErrInvalidMapFiles)
	failure := errors.New("codec down")
	codec := xpmmocks.NewMockMapCodec(t)
	codec.EXPECT().Rebuild("clinic", mock.Anything).Return(xpm.Rebuilt{}, failure).Once()
	_, err = newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Codec: codec})).LoadDiff(context.Background(), "clinic", base, file, nil)
	require.ErrorIs(t, err, failure)
}
