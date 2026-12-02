package exchange_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/exchange/mocks"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/clockkit"
	"git.stit.tech/stit-core/golibinfra/logkit"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/pgtest"
)

var now = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

type ucMocks struct {
	strategy *mocks.MockStrategy
	folders  *mocks.MockFolders
	maps     *mocks.MockMapRestorer
	journals *mocks.MockJournalRestorer
	mapRead  *mocks.MockMapReader
	journal  *mocks.MockJournalReader
}

// newUC — usecase на строгих моках портов и настоящей policy: вызов, которого кейс не ждёт, — провал.
func newUC(t *testing.T) (*exchange.Usecase, ucMocks) {
	t.Helper()
	m := ucMocks{
		mocks.NewMockStrategy(t), mocks.NewMockFolders(t), mocks.NewMockMapRestorer(t), mocks.NewMockJournalRestorer(t),
		mocks.NewMockMapReader(t), mocks.NewMockJournalReader(t),
	}
	uc := exchange.NewUsecase(exchange.UsecaseDeps{
		Strategy: m.strategy, Folders: m.folders, Maps: m.maps, Journals: m.journals, MapRead: m.mapRead, Journal: m.journal,
		Tx:    pgtest.Identity{},
		Clock: clockkit.NewFixed(now), Policy: exchange.NewPolicy(), Log: logkit.Nop(),
	})
	return uc, m
}

func clinicFiles(changes bool) []exchange.File {
	files := []exchange.File{
		{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")},
		{Name: "docs/xpm/clinic/map.comments.yaml", Absent: true},
		{Name: "docs/xpm/clinic/map.changes.yaml", Absent: true},
	}
	if changes {
		files[2] = exchange.File{Name: "docs/xpm/clinic/map.changes.yaml", Data: []byte("context: 1\n")}
	}
	return files
}

// «Сборка»: карта в базе не трогается; новая — файлы, проверка утилитой, те же файлы, затем журнал, карта и папка с
// отметкой агента в одной транзакции.
func TestLoadProject(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	warning := []exchange.Finding{{Code: "XPM-W01", Severity: "warning", Message: "нет этапов", File: "docs/xpm/clinic/map.yaml"}}
	m.strategy.EXPECT().Maps(mock.Anything, "p1").Return([]string{"atlas", "clinic"}, nil).Once()
	m.folders.EXPECT().Loaded(mock.Anything, "p1").Return([]string{"atlas"}, nil).Once()
	m.strategy.EXPECT().Files(mock.Anything, "p1", "clinic").Return(clinicFiles(true), nil).Twice()
	m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").Return(warning, nil).Once()
	m.journals.EXPECT().RestoreJournal(mock.MatchedBy(pgkit.InTx), "p1", "clinic", []byte("context: 1\n")).Return(nil).Once()
	m.maps.EXPECT().RestoreMap(mock.MatchedBy(pgkit.InTx), "p1", "clinic", []byte("xpm: 4\n")).Return(nil).Once()
	m.folders.EXPECT().Record(mock.MatchedBy(pgkit.InTx), "p1", "clinic", clinicFiles(true), exchange.Stamp{By: "агент", At: now}).
		Return(nil).Once()

	report, err := uc.LoadProject(identitytest.Admin("a1"), "p1")

	require.NoError(t, err)
	require.Equal(t, &exchange.LoadReport{Maps: []exchange.MapLoad{
		{Slug: "atlas", Outcome: exchange.OutcomeInBase, Findings: []exchange.Finding{}},
		{Slug: "clinic", Outcome: exchange.OutcomeLoaded, Findings: warning},
	}}, report)
}

// Нет файла правок — журнал восстанавливается пустым.
func TestLoadProject_NoChangesFile(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.strategy.EXPECT().Maps(mock.Anything, "p1").Return([]string{"clinic"}, nil).Once()
	m.folders.EXPECT().Loaded(mock.Anything, "p1").Return([]string{}, nil).Once()
	m.strategy.EXPECT().Files(mock.Anything, "p1", "clinic").Return(clinicFiles(false), nil).Twice()
	m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").Return([]exchange.Finding{}, nil).Once()
	m.journals.EXPECT().RestoreJournal(mock.Anything, "p1", "clinic", []byte(nil)).Return(nil).Once()
	m.maps.EXPECT().RestoreMap(mock.Anything, "p1", "clinic", []byte("xpm: 4\n")).Return(nil).Once()
	m.folders.EXPECT().Record(mock.Anything, "p1", "clinic", clinicFiles(false), exchange.Stamp{By: "агент", At: now}).Return(nil).Once()

	report, err := uc.LoadProject(identitytest.Admin("a1"), "p1")

	require.NoError(t, err)
	require.Equal(t, []exchange.MapLoad{{Slug: "clinic", Outcome: exchange.OutcomeLoaded, Findings: []exchange.Finding{}}}, report.Maps)
}

// Отказ проверки утилитой, файлы, изменённые за время загрузки, и сбой любого шага останавливают загрузку с ошибкой.
func TestLoadProject_Refused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	changed := clinicFiles(true)
	changed[0].Data = []byte("xpm: 4\nmap: {}\n")
	tests := []struct {
		name    string
		arrange func(m ucMocks)
		want    error
	}{
		{"maps of the fork", func(m ucMocks) {
			m.strategy.EXPECT().Maps(mock.Anything, "p1").Return(nil, exchange.ErrStrategyUnavailable).Once()
		}, exchange.ErrStrategyUnavailable},
		{"folders in the base", func(m ucMocks) {
			m.strategy.EXPECT().Maps(mock.Anything, "p1").Return([]string{"clinic"}, nil).Once()
			m.folders.EXPECT().Loaded(mock.Anything, "p1").Return(nil, exchange.ErrNotFound).Once()
		}, exchange.ErrNotFound},
		{"files", func(m ucMocks) {
			m.strategy.EXPECT().Maps(mock.Anything, "p1").Return([]string{"clinic"}, nil).Once()
			m.folders.EXPECT().Loaded(mock.Anything, "p1").Return([]string{}, nil).Once()
			m.strategy.EXPECT().Files(mock.Anything, "p1", "clinic").Return(nil, exchange.ErrInvalidMapFiles).Once()
		}, exchange.ErrInvalidMapFiles},
		{"layer check", func(m ucMocks) {
			m.strategy.EXPECT().Maps(mock.Anything, "p1").Return([]string{"clinic"}, nil).Once()
			m.folders.EXPECT().Loaded(mock.Anything, "p1").Return([]string{}, nil).Once()
			m.strategy.EXPECT().Files(mock.Anything, "p1", "clinic").Return(clinicFiles(true), nil).Once()
			m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").
				Return([]exchange.Finding{{Code: "XPM-E01", Severity: "error"}}, exchange.ErrLayerCheckFailed).Once()
		}, exchange.ErrLayerCheckFailed},
		{"files again", func(m ucMocks) {
			m.strategy.EXPECT().Maps(mock.Anything, "p1").Return([]string{"clinic"}, nil).Once()
			m.folders.EXPECT().Loaded(mock.Anything, "p1").Return([]string{}, nil).Once()
			m.strategy.EXPECT().Files(mock.Anything, "p1", "clinic").Return(clinicFiles(true), nil).Once()
			m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").Return([]exchange.Finding{}, nil).Once()
			m.strategy.EXPECT().Files(mock.Anything, "p1", "clinic").Return(nil, exchange.ErrStrategyUnavailable).Once()
		}, exchange.ErrStrategyUnavailable},
		{"files changed while loading", func(m ucMocks) {
			m.strategy.EXPECT().Maps(mock.Anything, "p1").Return([]string{"clinic"}, nil).Once()
			m.folders.EXPECT().Loaded(mock.Anything, "p1").Return([]string{}, nil).Once()
			m.strategy.EXPECT().Files(mock.Anything, "p1", "clinic").Return(clinicFiles(true), nil).Once()
			m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").Return([]exchange.Finding{}, nil).Once()
			m.strategy.EXPECT().Files(mock.Anything, "p1", "clinic").Return(changed, nil).Once()
		}, exchange.ErrFilesChanged},
		{"journal", func(m ucMocks) {
			loadable(m)
			m.journals.EXPECT().RestoreJournal(mock.Anything, "p1", "clinic", mock.Anything).Return(exchange.ErrInvalidMapFiles).Once()
		}, exchange.ErrInvalidMapFiles},
		{"map", func(m ucMocks) {
			loadable(m)
			m.journals.EXPECT().RestoreJournal(mock.Anything, "p1", "clinic", mock.Anything).Return(nil).Once()
			m.maps.EXPECT().RestoreMap(mock.Anything, "p1", "clinic", mock.Anything).Return(exchange.ErrFormatVersionMismatch).Once()
		}, exchange.ErrFormatVersionMismatch},
		{"folder", func(m ucMocks) {
			loadable(m)
			m.journals.EXPECT().RestoreJournal(mock.Anything, "p1", "clinic", mock.Anything).Return(nil).Once()
			m.maps.EXPECT().RestoreMap(mock.Anything, "p1", "clinic", mock.Anything).Return(nil).Once()
			m.folders.EXPECT().Record(mock.Anything, "p1", "clinic", mock.Anything, mock.Anything).Return(failure).Once()
		}, failure},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			tc.arrange(m)

			report, err := uc.LoadProject(identitytest.Admin("a1"), "p1")

			require.ErrorIs(t, err, tc.want)
			require.Nil(t, report)
		})
	}
}

// loadable — карта clinic новая, файлы те же до и после проверки, проверка без ошибок.
func loadable(m ucMocks) {
	m.strategy.EXPECT().Maps(mock.Anything, "p1").Return([]string{"clinic"}, nil).Once()
	m.folders.EXPECT().Loaded(mock.Anything, "p1").Return([]string{}, nil).Once()
	m.strategy.EXPECT().Files(mock.Anything, "p1", "clinic").Return(clinicFiles(true), nil).Twice()
	m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").Return([]exchange.Finding{}, nil).Once()
}

// Загрузку зовёт только админ: клиент и запрос без личности — отказ до портов.
func TestLoadProject_Forbidden(t *testing.T) {
	t.Parallel()
	for _, ctx := range []context.Context{identitytest.Client("u1"), context.Background()} {
		uc, _ := newUC(t)
		_, err := uc.LoadProject(ctx, "p1")
		var forbidden *policy.ForbiddenError
		require.ErrorAs(t, err, &forbidden)
	}
}

var (
	clinicFolder = exchange.Folder{Slug: "clinic", Access: "editable", Sync: "ok", Loaded: &exchange.Stamp{By: "агент", At: now}}
	clinicOrder  = exchange.Order{
		Stages: []string{"appeal"}, Channels: []string{"web"}, Nodes: []string{"1", "С1"}, Zones: []string{}, Corridors: []string{},
	}
	clinicMap = &exchange.Map{Name: "Запись к врачу", Status: "draft", Source: []byte("xpm: 4\n"), Order: clinicOrder}
	pending   = []exchange.Change{{N: 4, At: "2026-11-29T15:10:00+03:00", By: "агент", Action: "rename", State: "допущение", Refs: []string{"xpm:point:clinic/1"}}}
	clinicLog = &exchange.Journal{Version: 4, Pending: pending, Locked: []string{"xpm:point:clinic/1"}}
)

// Перечень — карты папок проекта: имя и статус из карты, версия журнала, папка как есть.
func TestListMaps(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
	m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(clinicMap, nil).Once()
	m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(clinicLog, nil).Once()

	list, err := uc.ListMaps(identitytest.Admin("a1"), "p1")

	require.NoError(t, err)
	require.Equal(t, []exchange.MapSummary{{Slug: "clinic", Name: "Запись к врачу", Status: "draft", Version: 4, Folder: clinicFolder}}, list)
}

// Карта целиком — снимок файла, порядок списков, неразобранные правки и занятые элементы.
func TestGetMap(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}, clinicFolder}, nil).Once()
	m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(clinicMap, nil).Once()
	m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(clinicLog, nil).Once()

	view, err := uc.GetMap(identitytest.Admin("a1"), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, &exchange.MapView{
		Summary: exchange.MapSummary{Slug: "clinic", Name: "Запись к врачу", Status: "draft", Version: 4, Folder: clinicFolder},
		Source:  []byte("xpm: 4\n"), Order: clinicOrder, Pending: pending, Locked: []string{"xpm:point:clinic/1"},
	}, view)
}

// Нет проекта, нет карты, сбой чтения карты или журнала — ошибка; не админ — отказ до портов.
func TestReadMaps_Refused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	tests := []struct {
		name    string
		arrange func(m ucMocks)
		want    error
	}{
		{"no project", func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return(nil, exchange.ErrNotFound).Twice()
		}, exchange.ErrNotFound},
		{"map", func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Twice()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(nil, exchange.ErrMapNotFound).Twice()
		}, exchange.ErrMapNotFound},
		{"journal", func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Twice()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(clinicMap, nil).Twice()
			m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(nil, failure).Twice()
		}, failure},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			tc.arrange(m)

			list, err := uc.ListMaps(identitytest.Admin("a1"), "p1")
			require.ErrorIs(t, err, tc.want)
			require.Nil(t, list)
			view, err := uc.GetMap(identitytest.Admin("a1"), "p1", "clinic")
			require.ErrorIs(t, err, tc.want)
			require.Nil(t, view)
		})
	}

	uc, m := newUC(t)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}}, nil).Once()
	_, err := uc.GetMap(identitytest.Admin("a1"), "p1", "clinic")
	require.ErrorIs(t, err, exchange.ErrMapNotFound, "a folder of another map only")

	for _, ctx := range []context.Context{identitytest.Client("u1"), context.Background()} {
		uc, _ := newUC(t)
		var forbidden *policy.ForbiddenError
		_, err := uc.ListMaps(ctx, "p1")
		require.ErrorAs(t, err, &forbidden)
		_, err = uc.GetMap(ctx, "p1", "clinic")
		require.ErrorAs(t, err, &forbidden)
	}
}
