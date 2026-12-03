// White-box (package module): адаптеры — неэкспортируемые типы, проверяется их маппинг полей и ошибок поверх
// настоящих Trusted поставщиков.
package module

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	journalmocks "git.stit.tech/stit-core-app/backend/internal/domain/journal/mocks"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	projectmocks "git.stit.tech/stit-core-app/backend/internal/domain/project/mocks"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	xpmmocks "git.stit.tech/stit-core-app/backend/internal/domain/xpm/mocks"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/pgtest"
)

type projectPorts struct {
	projects *projectmocks.MockProjectRepository
	folders  *projectmocks.MockMapFolderRepository
	fork     *projectmocks.MockStrategyFork
}

func newProjectPorts(t *testing.T) (*projectAdapter, projectPorts) {
	t.Helper()
	m := projectPorts{projectmocks.NewMockProjectRepository(t), projectmocks.NewMockMapFolderRepository(t), projectmocks.NewMockStrategyFork(t)}
	return newProjectAdapter(project.NewTrusted(project.TrustedDeps{Projects: m.projects, Folders: m.folders, Fork: m.fork, Tx: pgtest.Identity{}})), m
}

var acme = &project.Project{ID: "p1", Org: "acme", Strategy: "/projects/acme", State: project.StateActive}

// Перечень карт, файлы, находки и папки в базе — поля project как есть в типах exchange.
func TestProjectAdapter_Reads(t *testing.T) {
	t.Parallel()
	a, m := newProjectPorts(t)
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(acme, nil).Times(4)
	m.fork.EXPECT().Maps(mock.Anything, "/projects/acme").Return([]string{"clinic"}, nil).Once()
	m.fork.EXPECT().Rules(mock.Anything, "/projects/acme").Return([]project.Rule{{Code: "XPM-C06", Severity: "warning", Act: true}}, nil).Once()
	m.fork.EXPECT().Check(mock.Anything, "/projects/acme", "clinic").Return([]project.Finding{
		{Code: "XPM-W01", Severity: "warning", Message: "нет этапов", File: "docs/xpm/clinic/map.yaml"},
		{Code: "XPM-C02", Severity: "info", Message: "нет канала", File: "map.yaml", Ref: "xpm:point:clinic/5", Field: "channel"},
	}, []project.MapFile{
		{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}, {Name: "docs/xpm/clinic/map.changes.yaml", Absent: true},
	}, nil).Once()
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]*project.MapFolder{{Slug: "atlas"}, {Slug: "clinic"}}, nil).Once()
	m.fork.EXPECT().WriteAccess(mock.Anything, "/projects/acme", mock.Anything).Return(project.FilesWriteOpen).Twice()
	ctx := context.Background()

	slugs, err := a.Maps(ctx, "p1")
	require.NoError(t, err)
	require.Equal(t, []string{"clinic"}, slugs)
	rules, err := a.Rules(ctx, "p1")
	require.NoError(t, err)
	require.Equal(t, []exchange.Rule{{Code: "XPM-C06", Severity: "warning", Act: true}}, rules)
	findings, files, err := a.Check(ctx, "p1", "clinic")
	require.NoError(t, err)
	require.Equal(t, []exchange.Finding{
		{Code: "XPM-W01", Severity: "warning", Message: "нет этапов", File: "docs/xpm/clinic/map.yaml"},
		{Code: "XPM-C02", Severity: "info", Message: "нет канала", File: "map.yaml", Ref: "xpm:point:clinic/5", Field: "channel"},
	}, findings)
	require.Equal(t, []exchange.File{
		{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}, {Name: "docs/xpm/clinic/map.changes.yaml", Absent: true},
	}, files)
	loaded, err := a.Loaded(ctx, "p1")
	require.NoError(t, err)
	require.Equal(t, []string{"atlas", "clinic"}, loaded)

	a, m = newProjectPorts(t)
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, project.ErrNotFound).Once()
	_, err = a.Rules(ctx, "p1")
	require.ErrorIs(t, err, exchange.ErrNotFound, "the errors of the registry are translated")
}

// Папка новой карты заводится и получает отпечатки файлов и отметку загрузки — в транзакции вызывающего.
func TestProjectAdapter_Record(t *testing.T) {
	t.Parallel()
	a, m := newProjectPorts(t)
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	files := []exchange.File{{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}, {Name: "docs/xpm/clinic/map.changes.yaml", Absent: true}}
	fresh, err := project.NewMapFolder("p1", "clinic", project.AccessEditable, "")
	require.NoError(t, err)
	m.projects.EXPECT().GetByID(mock.MatchedBy(pgkit.InTx), "p1").Return(acme, nil).Twice()
	m.folders.EXPECT().Insert(mock.MatchedBy(pgkit.InTx), fresh).Return(nil).Once()
	m.folders.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(fresh, nil).Once()
	m.folders.EXPECT().Update(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(f *project.MapFolder) bool {
		return f.Loaded != nil && *f.Loaded == project.LoadStamp{By: "агент", At: at} && slices.Equal(f.Files, project.Fingerprints([]project.MapFile{
			{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}, {Name: "docs/xpm/clinic/map.changes.yaml", Absent: true},
		}))
	})).Return(nil).Once()

	err = a.Record(pgkit.WithTestTx(context.Background()), "p1", "clinic", files, exchange.Stamp{By: "агент", At: at})

	require.NoError(t, err)
}

// Ошибки методов project.Trusted, которые зовут методы адаптера (TrustedErrors[метод]), доходят до exchange своими
// sentinel'ами, а не чужими; сбой инфраструктуры — как есть.
func TestProjectAdapter_MapsProjectErrors(t *testing.T) {
	t.Parallel()
	translated := map[error]error{
		project.ErrNotFound:              exchange.ErrNotFound,
		project.ErrStrategyUnavailable:   exchange.ErrStrategyUnavailable,
		project.ErrOutsideProjects:       exchange.ErrStrategyUnavailable,
		project.ErrStrategyNotFound:      exchange.ErrStrategyUnavailable,
		project.ErrFormatVersionMismatch: exchange.ErrFormatVersionMismatch,
		project.ErrLayerCheckFailed:      exchange.ErrLayerCheckFailed,
		project.ErrLayerUtilityFailed:    exchange.ErrLayerUtilityFailed,
		project.ErrUnreadableMapFile:     exchange.ErrInvalidMapFiles,
		project.ErrInvalidMapFolder:      exchange.ErrInvalidMapFiles,
		project.ErrConcurrentUpdate:      exchange.ErrFilesChanged,
		project.ErrProjectArchived:       exchange.ErrProjectArchived,
	}
	for _, method := range []string{"ListMaps", "ReadMap", "CheckMap", "CheckRules", "ListMapFolders", "RecordMapFolderSync", "CreateMapFolder"} {
		for _, err := range project.TrustedErrors[method] {
			want, ok := translated[err]
			require.True(t, ok, "%s: %v has no translation", method, err)
			got := mapProjectErr(err)
			require.ErrorIs(t, got, want, "%s: %v", method, err)
			require.NotErrorIs(t, got, err, "%s: %v reaches exchange", method, err)
		}
	}
	failure := errors.New("db down")
	require.Equal(t, failure, mapProjectErr(failure))
	utility := mapProjectErr(fmt.Errorf("%w: exit 2: ValueError: no map", project.ErrLayerUtilityFailed))
	require.ErrorContains(t, utility, "exit 2: ValueError: no map", "the utility failure keeps its reason for the log")

	a, m := newProjectPorts(t)
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, project.ErrNotFound).Times(3)
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(acme, nil).Once()
	m.folders.EXPECT().Insert(mock.Anything, mock.Anything).Return(project.ErrConcurrentUpdate).Once()
	ctx := context.Background()
	_, err := a.Maps(ctx, "p1")
	require.ErrorIs(t, err, exchange.ErrNotFound)
	_, files, err := a.Check(ctx, "p1", "clinic")
	require.ErrorIs(t, err, exchange.ErrNotFound)
	require.Nil(t, files)
	_, err = a.Loaded(ctx, "p1")
	require.ErrorIs(t, err, exchange.ErrNotFound)
	require.ErrorIs(t, a.Record(ctx, "p1", "clinic", nil, exchange.Stamp{}), exchange.ErrFilesChanged)
}

func newMapsPorts(t *testing.T) (*mapsAdapter, *xpmmocks.MockMapRepository, *xpmmocks.MockMapCodec) {
	t.Helper()
	repo, codec := xpmmocks.NewMockMapRepository(t), xpmmocks.NewMockMapCodec(t)
	return newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: codec})), repo, codec
}

var lane = xpm.MapDocument{Name: "Запись к врачу", Status: "draft", Lanes: []xpm.Lane{{ID: "patient"}}}

// restoreMap — разбор карты и её запись, как в загрузке.
func restoreMap(a *mapsAdapter, source []byte) error {
	save, err := a.PrepareMap(context.Background(), "p1", "clinic", source)
	if err != nil {
		return err
	}
	return save(context.Background())
}

// Карта из файла ложится в базу через xpm.Trusted; каждая ошибка разбора и записи — свой sentinel exchange.
func TestMapsAdapter(t *testing.T) {
	t.Parallel()
	a, repo, codec := newMapsPorts(t)
	codec.EXPECT().Parse([]byte("xpm: 4\n")).Return(lane, nil).Once()
	repo.EXPECT().Save(mock.Anything, mock.MatchedBy(func(m *xpm.Map) bool { return m.ProjectID == "p1" && m.Slug == "clinic" })).Return(nil).Once()
	require.NoError(t, restoreMap(a, []byte("xpm: 4\n")))

	broken := lane
	broken.Links = []xpm.Link{{From: "1", To: "2"}}
	failure := errors.New("db down")
	tests := []struct {
		name    string
		arrange func(repo *xpmmocks.MockMapRepository, codec *xpmmocks.MockMapCodec)
		want    error
	}{
		{"invalid map", func(_ *xpmmocks.MockMapRepository, codec *xpmmocks.MockMapCodec) {
			codec.EXPECT().Parse(mock.Anything).Return(xpm.MapDocument{}, xpm.ErrInvalidMap).Once()
		}, exchange.ErrInvalidMapFiles},
		{"format", func(_ *xpmmocks.MockMapRepository, codec *xpmmocks.MockMapCodec) {
			codec.EXPECT().Parse(mock.Anything).Return(xpm.MapDocument{}, xpm.ErrFormatVersionMismatch).Once()
		}, exchange.ErrFormatVersionMismatch},
		{"broken reference", func(_ *xpmmocks.MockMapRepository, codec *xpmmocks.MockMapCodec) {
			codec.EXPECT().Parse(mock.Anything).Return(broken, nil).Once()
		}, exchange.ErrInvalidMapFiles},
		{"no project", func(repo *xpmmocks.MockMapRepository, codec *xpmmocks.MockMapCodec) {
			codec.EXPECT().Parse(mock.Anything).Return(lane, nil).Once()
			repo.EXPECT().Save(mock.Anything, mock.Anything).Return(xpm.ErrNotFound).Once()
		}, exchange.ErrNotFound},
		{"infrastructure", func(repo *xpmmocks.MockMapRepository, codec *xpmmocks.MockMapCodec) {
			codec.EXPECT().Parse(mock.Anything).Return(lane, nil).Once()
			repo.EXPECT().Save(mock.Anything, mock.Anything).Return(failure).Once()
		}, failure},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, repo, codec := newMapsPorts(t)
			tc.arrange(repo, codec)
			require.ErrorIs(t, restoreMap(a, []byte("xpm: 4\n")), tc.want)
		})
	}
}

func newJournalsPorts(t *testing.T) (*journalsAdapter, *journalmocks.MockJournalRepository, *journalmocks.MockJournalCodec) {
	t.Helper()
	repo, codec := journalmocks.NewMockJournalRepository(t), journalmocks.NewMockJournalCodec(t)
	return newJournalsAdapter(journal.NewTrusted(journal.TrustedDeps{Journals: repo, Codec: codec, Tx: pgtest.Identity{}})), repo, codec
}

// restoreJournal — разбор журнала и его запись, как в загрузке.
func restoreJournal(a *journalsAdapter, source []byte) error {
	save, err := a.PrepareJournal(context.Background(), "p1", "clinic", source)
	if err != nil {
		return err
	}
	return save(context.Background())
}

// Журнал из файла ложится в базу через journal.Trusted; каждая ошибка разбора и записи — свой sentinel exchange.
func TestJournalsAdapter(t *testing.T) {
	t.Parallel()
	a, repo, _ := newJournalsPorts(t)
	repo.EXPECT().Save(mock.Anything, &journal.Journal{ProjectID: "p1", Slug: "clinic", Changes: []journal.Change{}}).Return(nil).Once()
	require.NoError(t, restoreJournal(a, nil))

	failure := errors.New("db down")
	tests := []struct {
		name    string
		arrange func(repo *journalmocks.MockJournalRepository, codec *journalmocks.MockJournalCodec)
		want    error
	}{
		{"invalid journal", func(_ *journalmocks.MockJournalRepository, codec *journalmocks.MockJournalCodec) {
			codec.EXPECT().Parse(mock.Anything).Return(journal.Document{}, journal.ErrInvalidJournal).Once()
		}, exchange.ErrInvalidMapFiles},
		{"format", func(_ *journalmocks.MockJournalRepository, codec *journalmocks.MockJournalCodec) {
			codec.EXPECT().Parse(mock.Anything).Return(journal.Document{}, journal.ErrFormatVersionMismatch).Once()
		}, exchange.ErrFormatVersionMismatch},
		{"no project", func(repo *journalmocks.MockJournalRepository, codec *journalmocks.MockJournalCodec) {
			codec.EXPECT().Parse(mock.Anything).Return(journal.Document{MapRef: "xpm:map:clinic"}, nil).Once()
			repo.EXPECT().Save(mock.Anything, mock.Anything).Return(journal.ErrNotFound).Once()
		}, exchange.ErrNotFound},
		{"infrastructure", func(repo *journalmocks.MockJournalRepository, codec *journalmocks.MockJournalCodec) {
			codec.EXPECT().Parse(mock.Anything).Return(journal.Document{MapRef: "xpm:map:clinic"}, nil).Once()
			repo.EXPECT().Save(mock.Anything, mock.Anything).Return(failure).Once()
		}, failure},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a, repo, codec := newJournalsPorts(t)
			tc.arrange(repo, codec)
			require.ErrorIs(t, restoreJournal(a, []byte("context: 1\n")), tc.want)
		})
	}
}

// Папки карт — доступ, причина, состояние, отметка загрузки, время записи файлов и запись в папку как есть; без
// отметки — nil.
func TestProjectAdapter_List(t *testing.T) {
	t.Parallel()
	a, m := newProjectPorts(t)
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(acme, nil).Once()
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]*project.MapFolder{
		{Slug: "atlas", Access: project.AccessReadOnly, ReadOnlyReason: "чужая карта", Sync: project.SyncMissing},
		{
			Slug: "clinic", Access: project.AccessEditable, Sync: project.SyncOK, Loaded: &project.LoadStamp{By: "агент", At: at},
			WrittenAt: &at, Revision: 5, WrittenRevision: 4,
		},
	}, nil).Once()
	m.fork.EXPECT().WriteAccess(mock.Anything, "/projects/acme", "atlas").Return(project.FilesWriteClosed).Once()
	m.fork.EXPECT().WriteAccess(mock.Anything, "/projects/acme", "clinic").Return(project.FilesWriteOpen).Once()

	folders, err := a.List(context.Background(), "p1")

	require.NoError(t, err)
	require.Equal(t, []exchange.Folder{
		{Slug: "atlas", Access: "read-only", ReadOnlyReason: "чужая карта", Sync: "missing", FilesWrite: "closed"},
		{
			Slug: "clinic", Access: "editable", Sync: "ok", Loaded: &exchange.Stamp{By: "агент", At: at}, WrittenAt: &at,
			FilesWrite: "open", WrittenRevision: 4,
		},
	}, folders)

	a, m = newProjectPorts(t)
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(nil, project.ErrNotFound).Once()
	_, err = a.List(context.Background(), "p1")
	require.ErrorIs(t, err, exchange.ErrNotFound)
}

// Карта из базы — имя, статус, снимок, он же деревом и порядок списков; нет карты — ErrMapNotFound, сбой — как есть.
func TestMapsAdapter_Map(t *testing.T) {
	t.Parallel()
	a, repo, codec := newMapsPorts(t)
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{
		Name: "Запись к врачу", Status: "draft", Source: []byte("xpm: 4\n"),
		Order: xpm.ListOrder{Stages: []string{"appeal"}, Channels: []string{"web"}, Nodes: []string{"1"}, Zones: []string{"z1"}, Corridors: []string{"k1"}},
	}, nil).Once()
	codec.EXPECT().Tree([]byte("xpm: 4\n")).Return(map[string]any{"xpm": 4}, nil).Once()

	m, err := a.Map(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, &exchange.Map{
		Name: "Запись к врачу", Status: "draft", Source: []byte("xpm: 4\n"), Tree: map[string]any{"xpm": 4}, Order: exchange.Order{
			Stages: []string{"appeal"}, Channels: []string{"web"}, Nodes: []string{"1"}, Zones: []string{"z1"}, Corridors: []string{"k1"},
		},
	}, m)
	failure := errors.New("db down")
	for outcome, want := range map[error]error{xpm.ErrNotFound: exchange.ErrMapNotFound, failure: failure} {
		a, repo, _ := newMapsPorts(t)
		repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
		_, err := a.Map(context.Background(), "p1", "clinic")
		require.ErrorIs(t, err, want)
	}
}

// Адреса элементов карты в базе — из разбора снимка; каждая ошибка Refs — свой sentinel exchange: нет карты — нет
// карты, снимок не разобрать — файлы карты не по схеме; сбой — как есть.
func TestMapsAdapter_Refs(t *testing.T) {
	t.Parallel()
	a, repo, codec := newMapsPorts(t)
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{Source: []byte("xpm: 4\n")}, nil).Once()
	codec.EXPECT().Elements([]byte("xpm: 4\n"), "clinic").Return(xpm.Elements{Refs: []string{"xpm:point:clinic/1"}}, nil).Once()

	refs, err := a.Refs(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, []string{"xpm:point:clinic/1"}, refs)
	failure := errors.New("db down")
	translated := map[error]error{xpm.ErrNotFound: exchange.ErrMapNotFound, xpm.ErrInvalidMap: exchange.ErrInvalidMapFiles, failure: failure}
	require.ElementsMatch(t, xpm.TrustedErrors["Refs"], []error{xpm.ErrNotFound, xpm.ErrInvalidMap})
	for outcome, want := range translated {
		a, repo, codec := newMapsPorts(t)
		if errors.Is(outcome, xpm.ErrInvalidMap) {
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{Source: []byte("[")}, nil).Once()
			codec.EXPECT().Elements([]byte("["), "clinic").Return(xpm.Elements{}, outcome).Once()
		} else {
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
		}
		_, err := a.Refs(context.Background(), "p1", "clinic")
		require.ErrorIs(t, err, want)
		if !errors.Is(outcome, failure) {
			require.NotErrorIs(t, err, outcome, "%v reaches exchange", outcome)
		}
	}
}

// Поля вида — по схеме слоя из xpm как есть.
func TestMapsAdapter_Fields(t *testing.T) {
	t.Parallel()
	a, _, codec := newMapsPorts(t)
	codec.EXPECT().Fields("point").Return([]string{"id", "name"}).Once()

	require.Equal(t, []string{"id", "name"}, a.Fields("point"))
}

// Журнал из базы — версия, неразобранные правки с элементами и действующей правкой их мест (неразобранная правка агента
// стоит на карте) и занятые элементы; нет журнала — ErrMapNotFound, сбой — как есть.
func TestJournalsAdapter_Journal(t *testing.T) {
	t.Parallel()
	a, repo, _ := newJournalsPorts(t)
	name := journal.Item{Ref: "xpm:point:clinic/1", Field: "name", Op: journal.OpChange, Before: json.RawMessage(`"А"`), After: json.RawMessage(`"Б"`)}
	note := journal.Item{Ref: "xpm:point:clinic/2", Field: "note", Op: journal.OpChange, Before: json.RawMessage(`"а"`), After: json.RawMessage(`"б"`)}
	gone := journal.Item{Ref: "xpm:point:clinic/3", Op: journal.OpRemove, Before: json.RawMessage(`{"id":"3"}`)}
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&journal.Journal{Slug: "clinic", Changes: []journal.Change{
		{N: 1, At: "2026-11-29T14:05:00+03:00", By: "аналитик", Action: "rename", Refs: []string{name.Ref}, Items: []journal.Item{name}},
		{
			N: 2, At: "2026-11-29T15:10:00+03:00", By: "агент", Action: "rename", Refs: []string{name.Ref, note.Ref, gone.Ref},
			State: journal.StateAssumed, Items: []journal.Item{name, note, gone},
		},
	}}, nil).Once()

	j, err := a.Journal(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, &exchange.Journal{Version: 2, Pending: []exchange.Change{{
		N: 2, At: "2026-11-29T15:10:00+03:00", By: "агент", Action: "rename", State: "допущение", Refs: []string{name.Ref, note.Ref, gone.Ref},
		Items: []exchange.PlacedItem{
			{ChangeItem: exchange.ChangeItem(name), Behind: &exchange.ChangeStamp{N: 2, By: "агент", At: "2026-11-29T15:10:00+03:00"}},
			{ChangeItem: exchange.ChangeItem(note), Behind: &exchange.ChangeStamp{N: 2, By: "агент", At: "2026-11-29T15:10:00+03:00"}},
			{ChangeItem: exchange.ChangeItem(gone)},
		},
	}}, Locked: []string{name.Ref, note.Ref, gone.Ref}}, j, "a pending removal does not stand on the map: no change put the place")
	failure := errors.New("db down")
	for outcome, want := range map[error]error{journal.ErrNotFound: exchange.ErrMapNotFound, failure: failure} {
		a, repo, _ := newJournalsPorts(t)
		repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
		_, err := a.Journal(context.Background(), "p1", "clinic")
		require.ErrorIs(t, err, want)
	}
}

// Имя, статус, модальность и цель карт и журналы без правок — по slug; ошибки xpm и journal — свои sentinel exchange.
func TestReaders_Heads(t *testing.T) {
	t.Parallel()
	maps, repo, codec := newMapsPorts(t)
	repo.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).Return([]*xpm.Map{{Slug: "clinic", Name: "Запись к врачу", Status: "draft"}}, nil).Once()
	codec.EXPECT().Passport(mock.Anything).Return(xpm.Passport{Modality: "как есть", Purpose: "Найти потери записи"}, nil).Once()
	repo.EXPECT().Heads(mock.Anything, "p2", []string{"clinic"}).Return(nil, xpm.ErrNotFound).Once()
	journals, journalRepo, _ := newJournalsPorts(t)
	pendingStates := []string{journal.StateAssumed, journal.StateCollision}
	journalRepo.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}, pendingStates).
		Return(map[string]journal.Head{"clinic": {Version: 4, At: "2026-11-29T15:10:00+03:00", By: "агент", Pending: 2}}, nil).Once()
	journalRepo.EXPECT().Heads(mock.Anything, "p2", []string{"clinic"}, pendingStates).Return(nil, journal.ErrNotFound).Once()
	ctx := context.Background()

	heads, err := maps.Heads(ctx, "p1", []string{"clinic"})
	require.NoError(t, err)
	require.Equal(t, map[string]exchange.MapHead{
		"clinic": {Name: "Запись к врачу", Status: "draft", Modality: "как есть", Purpose: "Найти потери записи"},
	}, heads)
	_, err = maps.Heads(ctx, "p2", []string{"clinic"})
	require.ErrorIs(t, err, exchange.ErrNotFound)
	logs, err := journals.Heads(ctx, "p1", []string{"clinic"})
	require.NoError(t, err)
	require.Equal(t, map[string]exchange.JournalHead{"clinic": {Version: 4, At: "2026-11-29T15:10:00+03:00", By: "агент", Pending: 2}}, logs)
	_, err = journals.Heads(ctx, "p2", []string{"clinic"})
	require.ErrorIs(t, err, exchange.ErrNotFound)
}

// Карта и журнал уходят из базы через свои Trusted; их проекта нет — exchange.ErrNotFound, сбой — как есть.
func TestAdapters_Delete(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	for _, tc := range []struct {
		name string
		got  error
		want error
	}{{"none", nil, nil}, {"no project", xpm.ErrNotFound, exchange.ErrNotFound}, {"infrastructure", failure, failure}} {
		maps, repo, _ := newMapsPorts(t)
		repo.EXPECT().Delete(mock.Anything, "p1", "clinic").Return(tc.got).Once()
		err := maps.DeleteMap(context.Background(), "p1", "clinic")
		require.ErrorIs(t, err, tc.want, tc.name)
		if tc.want == nil {
			require.NoError(t, err)
		}
	}
	for _, tc := range []struct {
		name string
		got  error
		want error
	}{{"none", nil, nil}, {"no project", journal.ErrNotFound, exchange.ErrNotFound}, {"infrastructure", failure, failure}} {
		journals, repo, _ := newJournalsPorts(t)
		repo.EXPECT().Delete(mock.Anything, "p1", "clinic").Return(tc.got).Once()
		err := journals.DeleteJournal(context.Background(), "p1", "clinic")
		require.ErrorIs(t, err, tc.want, tc.name)
		if tc.want == nil {
			require.NoError(t, err)
		}
	}
}
