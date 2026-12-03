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
	"git.stit.tech/stit-core-app/backend/pkg/paging"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/clockkit"
	"git.stit.tech/stit-core/golibinfra/logkit"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/pgtest"
)

var now = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

type ucMocks struct {
	strategy   *mocks.MockStrategy
	folders    *mocks.MockFolders
	maps       *mocks.MockMapRestorer
	journals   *mocks.MockJournalRestorer
	mapRead    *mocks.MockMapReader
	journal    *mocks.MockJournalReader
	editor     *mocks.MockMapEditor
	changes    *mocks.MockJournalWriter
	signatures *mocks.MockSignatures
	builtin    *mocks.MockBuiltin
	planner    *mocks.MockMapPlanner
	comments   *mocks.MockCommentRestorer
	threads    *mocks.MockCommentReader
	posts      *mocks.MockCommentWriter
	findings   *mocks.MockFindings
}

// newUC — usecase на строгих моках портов и настоящей policy: вызов, которого кейс не ждёт, — провал.
func newUC(t *testing.T) (*exchange.Usecase, ucMocks) {
	t.Helper()
	return newLoggedUC(t, logkit.Nop())
}

// newLoggedUC — newUC с логгером log: кейс проверяет, что попало в лог.
func newLoggedUC(t *testing.T, log logkit.Logger) (*exchange.Usecase, ucMocks) {
	t.Helper()
	m := ucMocks{
		mocks.NewMockStrategy(t), mocks.NewMockFolders(t), mocks.NewMockMapRestorer(t), mocks.NewMockJournalRestorer(t),
		mocks.NewMockMapReader(t), mocks.NewMockJournalReader(t), mocks.NewMockMapEditor(t), mocks.NewMockJournalWriter(t),
		mocks.NewMockSignatures(t), mocks.NewMockBuiltin(t), mocks.NewMockMapPlanner(t), mocks.NewMockCommentRestorer(t),
		mocks.NewMockCommentReader(t), mocks.NewMockCommentWriter(t), mocks.NewMockFindings(t),
	}
	uc := exchange.NewUsecase(exchange.UsecaseDeps{
		Strategy: m.strategy, Folders: m.folders, Maps: m.maps, Journals: m.journals, MapRead: m.mapRead, Journal: m.journal,
		Editor: m.editor, Planner: m.planner, Changes: m.changes, Signatures: m.signatures, Builtin: m.builtin,
		Comments: m.comments, Threads: m.threads, Posts: m.posts, Findings: m.findings,
		Tx:    pgtest.Identity{},
		Clock: clockkit.NewFixed(now), Policy: exchange.NewPolicy(), Log: log,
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
		files = append(files, exchange.File{Name: "docs/xpm/clinic/map.findings.yaml", Data: []byte("context: 1\nmap: xpm:map:clinic\n")})
	}
	return files
}

// saveIn — запись, которую зовут только в транзакции; inTx — сколько раз позвали.
func saveIn(t *testing.T, inTx *int) exchange.Save {
	t.Helper()
	return func(ctx context.Context) error {
		require.True(t, pgkit.InTx(ctx), "the save runs in the load transaction")
		*inTx++
		return nil
	}
}

// «Сборка»: карта в базе не трогается; новая — проверка утилитой с файлами того же чтения, разбор журнала, карты и
// комментариев вне транзакции, затем их запись и папка с отметкой агента в одной транзакции.
func TestLoadProject(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	warning := []exchange.Finding{{Code: "XPM-W01", Severity: "warning", Message: "нет этапов", File: "docs/xpm/clinic/map.yaml"}}
	saved := 0
	files := clinicFiles(true)
	files[1] = exchange.File{Name: "docs/xpm/clinic/map.comments.yaml", Data: []byte("comments: []\n")}
	m.strategy.EXPECT().Maps(mock.Anything, "p1").Return([]string{"atlas", "clinic"}, nil).Once()
	m.folders.EXPECT().Loaded(mock.Anything, "p1").Return([]string{"atlas"}, nil).Once()
	m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").Return(warning, files, nil).Once()
	notInTx := mock.MatchedBy(func(ctx context.Context) bool { return !pgkit.InTx(ctx) })
	m.journals.EXPECT().PrepareJournal(notInTx, "p1", "clinic", []byte("context: 1\n")).Return(saveIn(t, &saved), nil).Once()
	m.maps.EXPECT().PrepareMap(notInTx, "p1", "clinic", []byte("xpm: 4\n")).Return(saveIn(t, &saved), nil).Once()
	m.comments.EXPECT().PrepareComments(notInTx, "p1", "clinic", []byte("comments: []\n")).Return(saveIn(t, &saved), nil).Once()
	m.findings.EXPECT().PrepareFindings(notInTx, "p1", "clinic", []byte("context: 1\nmap: xpm:map:clinic\n")).Return(saveIn(t, &saved), nil).Once()
	m.folders.EXPECT().Record(mock.MatchedBy(pgkit.InTx), "p1", "clinic", files, exchange.Stamp{By: "агент", At: now}).
		Return(nil).Once()

	report, err := uc.LoadProject(identitytest.Admin("a1"), "p1")

	require.NoError(t, err)
	require.Equal(t, &exchange.LoadReport{Maps: []exchange.MapLoad{
		{Slug: "atlas", Outcome: exchange.OutcomeInBase, Findings: []exchange.Finding{}},
		{Slug: "clinic", Outcome: exchange.OutcomeLoaded, Findings: warning},
	}}, report)
	require.Equal(t, 4, saved, "the journal, the map, the comments and the findings are written")
}

// Нет файла правок — журнал восстанавливается пустым.
func TestLoadProject_NoChangesFile(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.strategy.EXPECT().Maps(mock.Anything, "p1").Return([]string{"clinic"}, nil).Once()
	m.folders.EXPECT().Loaded(mock.Anything, "p1").Return([]string{}, nil).Once()
	saved := 0
	m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").Return([]exchange.Finding{}, clinicFiles(false), nil).Once()
	m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", []byte(nil)).Return(saveIn(t, &saved), nil).Once()
	m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", []byte("xpm: 4\n")).Return(saveIn(t, &saved), nil).Once()
	m.comments.EXPECT().PrepareComments(mock.Anything, "p1", "clinic", []byte(nil)).Return(saveIn(t, &saved), nil).Once()
	m.findings.EXPECT().PrepareFindings(mock.Anything, "p1", "clinic", []byte(nil)).Return(saveIn(t, &saved), nil).Once()
	m.folders.EXPECT().Record(mock.Anything, "p1", "clinic", clinicFiles(false), exchange.Stamp{By: "агент", At: now}).Return(nil).Once()

	report, err := uc.LoadProject(identitytest.Admin("a1"), "p1")

	require.NoError(t, err)
	require.Equal(t, []exchange.MapLoad{{Slug: "clinic", Outcome: exchange.OutcomeLoaded, Findings: []exchange.Finding{}}}, report.Maps)
}

// Отказ проверки утилитой и сбой любого шага останавливают загрузку с ошибкой, в тексте которой — карта.
func TestLoadProject_Refused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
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
		{"layer check", func(m ucMocks) {
			m.strategy.EXPECT().Maps(mock.Anything, "p1").Return([]string{"clinic"}, nil).Once()
			m.folders.EXPECT().Loaded(mock.Anything, "p1").Return([]string{}, nil).Once()
			m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").
				Return([]exchange.Finding{{Code: "XPM-E01", Severity: "error"}}, nil, exchange.ErrLayerCheckFailed).Once()
		}, exchange.ErrLayerCheckFailed},
		{"journal", func(m ucMocks) {
			loadable(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", mock.Anything).Return(nil, exchange.ErrInvalidMapFiles).Once()
		}, exchange.ErrInvalidMapFiles},
		{"map", func(m ucMocks) {
			loadable(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", mock.Anything).Return(nil, exchange.ErrFormatVersionMismatch).Once()
		}, exchange.ErrFormatVersionMismatch},
		{"comments", func(m ucMocks) {
			loadable(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "p1", "clinic", mock.Anything).Return(nil, exchange.ErrInvalidMapFiles).Once()
		}, exchange.ErrInvalidMapFiles},
		{"findings", func(m ucMocks) {
			loadable(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.findings.EXPECT().PrepareFindings(mock.Anything, "p1", "clinic", mock.Anything).Return(nil, exchange.ErrInvalidMapFiles).Once()
		}, exchange.ErrInvalidMapFiles},
		{"journal write", func(m ucMocks) {
			loadable(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", mock.Anything).
				Return(func(context.Context) error { return exchange.ErrNotFound }, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.findings.EXPECT().PrepareFindings(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
		}, exchange.ErrNotFound},
		{"map write", func(m ucMocks) {
			loadable(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", mock.Anything).
				Return(func(context.Context) error { return failure }, nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.findings.EXPECT().PrepareFindings(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
		}, failure},
		{"comments write", func(m ucMocks) {
			loadable(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "p1", "clinic", mock.Anything).
				Return(func(context.Context) error { return exchange.ErrNotFound }, nil).Once()
			m.findings.EXPECT().PrepareFindings(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
		}, exchange.ErrNotFound},
		{"findings write", func(m ucMocks) {
			loadable(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.findings.EXPECT().PrepareFindings(mock.Anything, "p1", "clinic", mock.Anything).
				Return(func(context.Context) error { return exchange.ErrNotFound }, nil).Once()
		}, exchange.ErrNotFound},
		{"folder", func(m ucMocks) {
			loadable(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
			m.findings.EXPECT().PrepareFindings(mock.Anything, "p1", "clinic", mock.Anything).Return(noSave, nil).Once()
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
			if !errors.Is(tc.want, exchange.ErrStrategyUnavailable) && !errors.Is(tc.want, exchange.ErrNotFound) {
				require.ErrorContains(t, err, "map clinic: ")
			}
		})
	}
}

func noSave(context.Context) error { return nil }

// loadable — карта clinic новая, проверка без ошибок отдаёт файлы карты.
func loadable(m ucMocks) {
	m.strategy.EXPECT().Maps(mock.Anything, "p1").Return([]string{"clinic"}, nil).Once()
	m.folders.EXPECT().Loaded(mock.Anything, "p1").Return([]string{}, nil).Once()
	m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").Return([]exchange.Finding{}, clinicFiles(true), nil).Once()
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
	clinicTree = map[string]any{"xpm": 4}
	clinicMap  = &exchange.Map{Name: "Запись к врачу", Status: "draft", Source: []byte("xpm: 4\n"), Tree: clinicTree, Order: clinicOrder}
	pending    = []exchange.Change{{N: 4, At: "2026-11-29T15:10:00+03:00", By: "агент", Action: "rename", State: "допущение", Refs: []string{"xpm:point:clinic/1"}}}
	clinicLog  = &exchange.Journal{Version: 4, Pending: pending, Locked: []string{"xpm:point:clinic/1"}}
)

// Перечень — страница папок проекта: имя, статус, модальность и цель карт страницы одним чтением, журналы без правок —
// другим, папка как есть; у карты — последняя правка и число неразобранных; всего — все папки проекта.
func TestListMaps(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	atlas := exchange.Folder{Slug: "atlas"}
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{atlas, clinicFolder, {Slug: "zeta"}}, nil).Once()
	m.builtin.EXPECT().Default(mock.Anything).Return(nil, nil).Once()
	m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).
		Return(map[string]exchange.MapHead{
			"clinic": {Name: "Запись к врачу", Status: "draft", Modality: "как есть", Purpose: "Найти, где теряется запись"},
		}, nil).Once()
	m.journal.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).Return(map[string]exchange.JournalHead{
		"clinic": {Version: 4, At: "2026-11-29T15:10:00+03:00", By: "агент", Pending: 2},
	}, nil).Once()

	list, total, err := uc.ListMaps(identitytest.Admin("a1"), "p1", paging.Page{Number: 2, Size: 1})

	require.NoError(t, err)
	require.Equal(t, 3, total)
	require.Equal(t, []exchange.MapCard{{
		Summary:  exchange.MapSummary{Slug: "clinic", Name: "Запись к врачу", Status: "draft", Version: 4, Folder: clinicFolder},
		Modality: "как есть", Purpose: "Найти, где теряется запись", Last: &exchange.Edit{At: "2026-11-29T15:10:00+03:00", By: "агент"},
		Pending: 2,
	}}, list)
}

// Карта без правок — версия 0 и последней правки нет.
func TestListMaps_NoChanges(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
	m.builtin.EXPECT().Default(mock.Anything).Return(nil, nil).Once()
	m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).
		Return(map[string]exchange.MapHead{"clinic": {Name: "Запись к врачу", Status: "draft"}}, nil).Once()
	m.journal.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).
		Return(map[string]exchange.JournalHead{"clinic": {}}, nil).Once()

	list, _, err := uc.ListMaps(identitytest.Admin("a1"), "p1", paging.Page{})

	require.NoError(t, err)
	require.Equal(t, []exchange.MapCard{{
		Summary: exchange.MapSummary{Slug: "clinic", Name: "Запись к врачу", Status: "draft", Folder: clinicFolder},
	}}, list)
}

// Страница за последней — пустая, всего — все папки.
func TestListMaps_PastTheEnd(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
	m.builtin.EXPECT().Default(mock.Anything).Return(nil, nil).Once()
	m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{}).Return(map[string]exchange.MapHead{}, nil).Once()
	m.journal.EXPECT().Heads(mock.Anything, "p1", []string{}).Return(map[string]exchange.JournalHead{}, nil).Once()

	list, total, err := uc.ListMaps(identitytest.Admin("a1"), "p1", paging.Page{Number: 3, Size: 20})

	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Empty(t, list)
}

// Карта целиком — снимок файла и он же деревом, порядок списков, неразобранные правки, занятые элементы и сводка
// веток комментариев для опроса; журнал читается раньше карты. Сводку не прочесть — ошибка.
func TestGetMap(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	changed := time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}, clinicFolder}, nil).Once()
	m.builtin.EXPECT().Default(mock.Anything).Return(nil, nil).Once()
	logRead := m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(clinicLog, nil).Once()
	m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(clinicMap, nil).Once().NotBefore(logRead)
	m.threads.EXPECT().Head(mock.Anything, "p1", "clinic").Return(exchange.CommentsHead{Open: 2, ChangedAt: &changed}, nil).Once()

	view, err := uc.GetMap(identitytest.Admin("a1"), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, &exchange.MapView{
		Summary: exchange.MapSummary{Slug: "clinic", Name: "Запись к врачу", Status: "draft", Version: 4, Folder: clinicFolder},
		Source:  []byte("xpm: 4\n"), Order: clinicOrder, Pending: pending, Locked: []string{"xpm:point:clinic/1"},
		Tree: clinicTree, Comments: exchange.CommentsHead{Open: 2, ChangedAt: &changed},
	}, view)

	failure := errors.New("db down")
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
	m.builtin.EXPECT().Default(mock.Anything).Return(nil, nil).Once()
	m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(clinicLog, nil).Once()
	m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(clinicMap, nil).Once()
	m.threads.EXPECT().Head(mock.Anything, "p1", "clinic").Return(exchange.CommentsHead{}, failure).Once()
	none, err := uc.GetMap(identitytest.Admin("a1"), "p1", "clinic")
	require.ErrorIs(t, err, failure)
	require.Nil(t, none)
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
			m.builtin.EXPECT().Default(mock.Anything).Return(nil, nil).Twice()
			m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).Return(map[string]exchange.MapHead{}, nil).Once()
			m.journal.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).
				Return(map[string]exchange.JournalHead{"clinic": {Version: 4}}, nil).Once()
			m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(clinicLog, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(nil, exchange.ErrMapNotFound).Once()
		}, exchange.ErrMapNotFound},
		{"journal", func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Twice()
			m.builtin.EXPECT().Default(mock.Anything).Return(nil, nil).Twice()
			m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).
				Return(map[string]exchange.MapHead{"clinic": {Name: "Запись к врачу"}}, nil).Once()
			m.journal.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).Return(nil, failure).Once()
			m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		}, failure},
		{"heads", func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Twice()
			m.builtin.EXPECT().Default(mock.Anything).Return(nil, nil).Twice()
			m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).Return(nil, failure).Once()
			m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(clinicLog, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		}, failure},
		{"no journal", func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Twice()
			m.builtin.EXPECT().Default(mock.Anything).Return(nil, nil).Twice()
			m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).
				Return(map[string]exchange.MapHead{"clinic": {Name: "Запись к врачу"}}, nil).Once()
			m.journal.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).Return(map[string]exchange.JournalHead{}, nil).Once()
			m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(nil, exchange.ErrMapNotFound).Once()
		}, exchange.ErrMapNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			tc.arrange(m)

			list, total, err := uc.ListMaps(identitytest.Admin("a1"), "p1", paging.Page{})
			require.ErrorIs(t, err, tc.want)
			require.Nil(t, list)
			require.Zero(t, total)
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
		_, _, err := uc.ListMaps(ctx, "p1", paging.Page{})
		require.ErrorAs(t, err, &forbidden)
		_, err = uc.GetMap(ctx, "p1", "clinic")
		require.ErrorAs(t, err, &forbidden)
	}
}
