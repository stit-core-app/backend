package exchange_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/logtest"
)

var (
	fileMap     = []byte("xpm: 4\n# файлы\n")
	fileChanges = []byte("context: 1\n# файлы\n")
	loadSeen    = []exchange.Fingerprint{{Name: "docs/xpm/clinic/map.yaml", SHA256: "aa"}, {Name: "docs/xpm/clinic/map.changes.yaml", SHA256: "cc"}}
	ownEdit     = exchange.Change{N: 2, At: "2026-12-02T10:00:00Z", By: "Аналитик", Action: "add", Refs: []string{"xpm:point:clinic/18"}}
	theirEdit   = exchange.Change{N: 2, At: "2026-12-02T11:00:00Z", By: "Другой", Action: "edit", Refs: []string{"xpm:point:clinic/3"}}
	renamed     = exchange.ChangeItem{Ref: "xpm:point:clinic/5", Field: "name", Op: "изменение", Before: json.RawMessage(`"a"`), After: json.RawMessage(`"b"`)}
	dropped     = exchange.ChangeItem{Ref: "xpm:point:clinic/7", Op: "удаление", Before: json.RawMessage(`{"id":"7"}`)}
)

// loadDisk — папка clinic на диске: карта и журнал, изменённые мимо приложения.
func loadDisk() []exchange.DiskFile {
	return []exchange.DiskFile{
		{File: exchange.File{Name: "docs/xpm/clinic/map.yaml", Data: fileMap}, SHA256: "aa"},
		{File: exchange.File{Name: "docs/xpm/clinic/map.changes.yaml", Data: fileChanges}, SHA256: "cc"},
	}
}

func loadFiles() []exchange.File {
	return []exchange.File{{Name: "docs/xpm/clinic/map.yaml", Data: fileMap}, {Name: "docs/xpm/clinic/map.changes.yaml", Data: fileChanges}}
}

// loadState — база и файлы загрузки: состояние папки, журнал и выгрузка базы, журнал файлов и расчёт переноса; файлы
// папки сверх loadDisk — extra.
type loadState struct {
	sync     string
	base     []exchange.Change
	source   []byte
	changes  []byte
	theirs   *exchange.FileJournal
	transfer []exchange.ChangeItem
	extra    []exchange.DiskFile
}

// differ — файлы карты не те, что в базе: в базе на правку меньше, перенос — переименование, потеря — удалённый узел.
func differ() loadState {
	return loadState{
		sync: "ok", base: []exchange.Change{agentChange}, source: baseSource, changes: baseChanges,
		theirs:   &exchange.FileJournal{Changes: []exchange.Change{agentChange, theirEdit}, Items: []exchange.ChangeItem{renamed}, Pending: []exchange.ChangeItem{}},
		transfer: []exchange.ChangeItem{renamed},
	}
}

// arrangeLoad — ожидания до подтверждения: папки проекта, диск и проверка утилитой — до транзакции; замок папки, диск,
// выгрузка и журнал базы, журнал файлов и расчёт — в ней.
func arrangeLoad(m ucMocks, s loadState) {
	disk, files := append(loadDisk(), s.extra...), loadFiles()
	for _, f := range s.extra {
		files = append(files, f.File)
	}
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}, {Slug: "clinic", Sync: s.sync}}, nil).Once()
	m.folders.EXPECT().Files(mock.Anything, "p1", "clinic").Return(disk, nil).Once()
	m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").Return([]exchange.Finding{{Code: "XPM-W01", Severity: "warning"}}, files, nil).Once()
	lock := m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(false, nil).Once()
	m.folders.EXPECT().Files(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(disk, nil).Once().NotBefore(lock)
	m.mapRead.EXPECT().Map(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(&exchange.Map{Source: s.source}, nil).Once().NotBefore(lock)
	m.changes.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(s.changes, nil).Once().NotBefore(lock)
	m.posts.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(nil, nil).Once().NotBefore(lock)
	m.findings.EXPECT().Export(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(nil, nil).Once().NotBefore(lock)
	m.journal.EXPECT().Changes(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(s.base, nil).Once().NotBefore(lock)
	m.journal.EXPECT().FileJournal(mock.MatchedBy(pgkit.InTx), "p1", "clinic", fileChanges).Return(s.theirs, nil).Once()
	m.planner.EXPECT().LoadDiff(mock.MatchedBy(pgkit.InTx), "clinic", s.source, fileMap, s.theirs.Items).
		Return(&exchange.LoadDiff{Transfer: s.transfer, Losses: []exchange.ChangeItem{dropped}}, nil).Once()
}

// Показ называет случай по журналам и файлам: правку узнают по времени, автору и действию, по порядку; файлы те же —
// загружать нечего, правки те же — решает человек; изменённые внутри правки — номерами. Ничего не пишется.
func TestLoadMapFolder_Plan(t *testing.T) {
	t.Parallel()
	assumed := exchange.Change{N: 1, At: agentChange.At, By: agentChange.By, Action: agentChange.Action, State: "допущение"}
	extended := exchange.Change{N: 1, At: agentChange.At, By: agentChange.By, Action: agentChange.Action, Refs: []string{"xpm:point:clinic/1"}}
	tests := []struct {
		name    string
		change  func(s *loadState)
		want    string
		new     []int
		inside  []int
		diverge *exchange.Divergence
	}{
		{"new changes in the files", func(*loadState) {}, exchange.PlanLoad, []int{2}, []int{}, nil},
		{"the same files", func(s *loadState) {
			s.source, s.changes, s.theirs.Changes = fileMap, fileChanges, s.base
		}, exchange.PlanUnchanged, []int{}, []int{}, nil},
		{"the same changes, other map", func(s *loadState) {
			s.changes, s.theirs.Changes = fileChanges, s.base
		}, exchange.PlanEither, []int{}, []int{}, nil},
		{"the same changes, other changes file", func(s *loadState) {
			s.source, s.theirs.Changes = fileMap, s.base
		}, exchange.PlanEither, []int{}, []int{}, nil},
		{"the same map and changes, other files of the folder", func(s *loadState) {
			s.sync, s.source, s.changes, s.theirs.Changes = "changed", fileMap, fileChanges, s.base
		}, exchange.PlanEither, []int{}, []int{}, nil},
		{"a change decided elsewhere", func(s *loadState) {
			s.base, s.theirs.Changes = []exchange.Change{assumed}, s.base
		}, exchange.PlanEither, []int{}, []int{1}, nil},
		{"a change extended elsewhere", func(s *loadState) {
			s.theirs.Changes = []exchange.Change{extended, theirEdit}
		}, exchange.PlanLoad, []int{2}, []int{1}, nil},
		{"the base is ahead", func(s *loadState) {
			s.base, s.theirs.Changes = []exchange.Change{agentChange, ownEdit}, s.base
		}, exchange.PlanOverwrite, []int{}, []int{}, nil},
		{"both are ahead", func(s *loadState) {
			s.base = []exchange.Change{agentChange, ownEdit}
		}, exchange.PlanDiverged, []int{}, []int{}, &exchange.Divergence{FirstOwn: 2, Theirs: []int{2}}},
		{"other time", func(s *loadState) {
			s.theirs.Changes = []exchange.Change{{N: 1, At: "2026-11-30T00:00:00Z", By: agentChange.By, Action: agentChange.Action}}
		}, exchange.PlanDiverged, []int{}, []int{}, &exchange.Divergence{FirstOwn: 1, Theirs: []int{1}}},
		{"other author", func(s *loadState) {
			s.theirs.Changes = []exchange.Change{{N: 1, At: agentChange.At, By: "Другой", Action: agentChange.Action}, theirEdit}
		}, exchange.PlanDiverged, []int{}, []int{}, &exchange.Divergence{FirstOwn: 1, Theirs: []int{1, 2}}},
		{"other action", func(s *loadState) {
			s.theirs.Changes = []exchange.Change{{N: 1, At: agentChange.At, By: agentChange.By, Action: "add"}}
		}, exchange.PlanDiverged, []int{}, []int{}, &exchange.Divergence{FirstOwn: 1, Theirs: []int{1}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			s := differ()
			tc.change(&s)
			arrangeLoad(m, s)

			got, err := uc.LoadMapFolder(identitytest.Admin("a1"), exchange.LoadMapFolderInput{ProjectID: "p1", Slug: "clinic"})

			require.NoError(t, err)
			require.Equal(t, &exchange.LoadPlanReport{
				Case: tc.want, Files: loadSeen, Losses: []exchange.ChangeItem{dropped}, New: tc.new, ChangedInside: tc.inside,
				Transfer: []exchange.ChangeItem{renamed}, Divergence: tc.diverge, Findings: []exchange.Finding{{Code: "XPM-W01", Severity: "warning"}},
			}, got)
		})
	}
}

// Перенос задевает неразобранную правку журнала файлов: меняет её элемент — остановка по элементу с обоими значениями;
// переставляет дорожку, которая была в журнале, когда неразобранная правка тоже переставляет дорожки, — по списку;
// новая дорожка не в конце и перестановки без неразобранной перестановки дорожек загрузку не останавливают.
func TestLoadMapFolder_Stop(t *testing.T) {
	t.Parallel()
	moveA := exchange.ChangeItem{Ref: "xpm:lane:clinic/a", Op: "перестановка", Before: json.RawMessage(`null`), After: json.RawMessage(`"b"`)}
	moveB := exchange.ChangeItem{Ref: "xpm:lane:clinic/b", Op: "перестановка", Before: json.RawMessage(`"a"`), After: json.RawMessage(`null`)}
	addB := exchange.ChangeItem{Ref: "xpm:lane:clinic/b", Op: "добавление", After: json.RawMessage(`{"id":"b"}`)}
	nameB := exchange.ChangeItem{Ref: "xpm:lane:clinic/b", Field: "name", Op: "добавление", After: json.RawMessage(`"Б"`)}
	pendingMove := exchange.ChangeItem{Ref: "xpm:lane:clinic/c", Op: "перестановка", Before: json.RawMessage(`null`), After: json.RawMessage(`"a"`)}
	tests := []struct {
		name     string
		transfer []exchange.ChangeItem
		pending  []exchange.ChangeItem
		want     *exchange.LoadStop
	}{
		{
			"an element of a pending change",
			[]exchange.ChangeItem{moveB, renamed},
			[]exchange.ChangeItem{{Ref: renamed.Ref, Op: "удаление"}},
			&exchange.LoadStop{Kind: exchange.StopElement, Ref: renamed.Ref, Field: "name", Journal: renamed.Before, File: renamed.After},
		},
		{
			"a lane of a pending move",
			[]exchange.ChangeItem{nameB, moveB},
			[]exchange.ChangeItem{pendingMove},
			&exchange.LoadStop{Kind: exchange.StopList, Ref: moveB.Ref, Journal: moveB.Before, File: moveB.After},
		},
		{
			"the first lane moved",
			[]exchange.ChangeItem{addB, moveB, moveA},
			[]exchange.ChangeItem{pendingMove},
			&exchange.LoadStop{Kind: exchange.StopList, Ref: moveA.Ref, Journal: moveA.Before, File: moveA.After},
		},
		{"a new lane in the middle", []exchange.ChangeItem{addB, moveB}, []exchange.ChangeItem{pendingMove}, nil},
		{"moves without a pending move", []exchange.ChangeItem{moveB}, []exchange.ChangeItem{{Ref: "xpm:point:clinic/1", Op: "перестановка"}}, nil},
		{"a pending rename of a lane", []exchange.ChangeItem{moveB}, []exchange.ChangeItem{{Ref: "xpm:lane:clinic/c", Field: "name", Op: "изменение"}}, nil},
		{"a pending change elsewhere", []exchange.ChangeItem{renamed}, []exchange.ChangeItem{{Ref: "xpm:point:clinic/1", Op: "изменение"}}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			s := differ()
			s.theirs.Pending, s.transfer = tc.pending, tc.transfer
			arrangeLoad(m, s)

			got, err := uc.LoadMapFolder(identitytest.Admin("a1"), exchange.LoadMapFolderInput{ProjectID: "p1", Slug: "clinic"})

			require.NoError(t, err)
			require.Equal(t, tc.want, got.Stop)
			require.Equal(t, tc.transfer, got.Transfer)
		})
	}
}

// arrangeSave — запись загрузки в транзакции: журнал, карта и комментарии файлов (файла комментариев нет), у папки —
// файлы проверки и отметка stamp.
func arrangeSave(t *testing.T, m ucMocks, stamp exchange.Stamp, saved *int) {
	t.Helper()
	m.journals.EXPECT().PrepareJournal(mock.MatchedBy(pgkit.InTx), "p1", "clinic", fileChanges).Return(saveIn(t, saved), nil).Once()
	m.maps.EXPECT().PrepareMap(mock.MatchedBy(pgkit.InTx), "p1", "clinic", fileMap).Return(saveIn(t, saved), nil).Once()
	m.comments.EXPECT().PrepareComments(mock.MatchedBy(pgkit.InTx), "p1", "clinic", []byte(nil)).Return(saveIn(t, saved), nil).Once()
	m.findings.EXPECT().PrepareFindings(mock.MatchedBy(pgkit.InTx), "p1", "clinic", []byte(nil)).Return(saveIn(t, saved), nil).Once()
	m.folders.EXPECT().Reload(mock.MatchedBy(pgkit.InTx), "p1", "clinic", loadFiles(), stamp).Return(nil).Once()
}

// Подтверждение показа: журнал и карта файлов — в базу, у папки — отметка загрузки с подписью человека и временем
// часов, в той же транзакции, что план; в логе — случай и сколько правок и переноса.
func TestLoadMapFolder_Confirm(t *testing.T) {
	t.Parallel()
	rec := logtest.Capture()
	uc, m := newLoggedUC(t, rec)
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	arrangeLoad(m, differ())
	saved := 0
	arrangeSave(t, m, exchange.Stamp{By: "Аналитик", At: now}, &saved)

	got, err := uc.LoadMapFolder(identitytest.Admin("a1"), exchange.LoadMapFolderInput{ProjectID: "p1", Slug: "clinic", Confirm: true, Seen: loadSeen})

	require.NoError(t, err)
	require.Equal(t, 4, saved, "the journal, the map, the comments and the findings")
	require.Equal(t, &exchange.Stamp{By: "Аналитик", At: now}, got.Loaded)
	require.Equal(t, exchange.PlanLoad, got.Case)
	entry, ok := rec.Find(slog.LevelInfo, "map loaded from changed files")
	require.True(t, ok)
	require.Equal(t, []any{"p1", "clinic", exchange.PlanLoad}, []any{entry.Str("project_id"), entry.Str("map"), entry.Str("case")})
	require.Equal(t, []any{json.Number("1"), json.Number("1")}, []any{entry.KV["new"], entry.KV["transfer"]})
}

// Файл находок папки загрузка берёт в базу вместе с картой.
func TestLoadMapFolder_ConfirmFindings(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	found := exchange.File{Name: "docs/xpm/clinic/map.findings.yaml", Data: []byte("context: 1\nmap: xpm:map:clinic\nfindings: []\n")}
	s := differ()
	s.extra = []exchange.DiskFile{{File: found, SHA256: "ff"}}
	arrangeLoad(m, s)
	saved := 0
	inTx := mock.MatchedBy(pgkit.InTx)
	m.journals.EXPECT().PrepareJournal(inTx, "p1", "clinic", fileChanges).Return(saveIn(t, &saved), nil).Once()
	m.maps.EXPECT().PrepareMap(inTx, "p1", "clinic", fileMap).Return(saveIn(t, &saved), nil).Once()
	m.comments.EXPECT().PrepareComments(inTx, "p1", "clinic", []byte(nil)).Return(saveIn(t, &saved), nil).Once()
	m.findings.EXPECT().PrepareFindings(inTx, "p1", "clinic", found.Data).Return(saveIn(t, &saved), nil).Once()
	stamp := exchange.Stamp{By: "Аналитик", At: now}
	m.folders.EXPECT().Reload(inTx, "p1", "clinic", append(loadFiles(), found), stamp).Return(nil).Once()
	seen := append(slices.Clone(loadSeen), exchange.Fingerprint{Name: found.Name, SHA256: "ff"})

	got, err := uc.LoadMapFolder(identitytest.Admin("a1"), exchange.LoadMapFolderInput{ProjectID: "p1", Slug: "clinic", Confirm: true, Seen: seen})

	require.NoError(t, err)
	require.Equal(t, 4, saved, "the journal, the map, the comments and the findings of the file")
	require.Equal(t, &stamp, got.Loaded)
}

// Загрузку агента и выбор «загрузить» из «загрузить или перезаписать» подписывает «агент»; подпись не читается.
func TestLoadMapFolder_ConfirmByAgent(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	s := differ()
	s.theirs.Changes = s.base
	arrangeLoad(m, s)
	saved := 0
	arrangeSave(t, m, exchange.Stamp{By: "агент", At: now}, &saved)
	agent := identitytest.With(identity.Identity{UserID: "a1", Role: identity.RoleAdmin, Agent: true})

	got, err := uc.LoadMapFolder(agent, exchange.LoadMapFolderInput{ProjectID: "p1", Slug: "clinic", Confirm: true, Seen: loadSeen})

	require.NoError(t, err)
	require.Equal(t, exchange.PlanEither, got.Case)
	require.Equal(t, &exchange.Stamp{By: "агент", At: now}, got.Loaded)
}

// Повтор тех же файлов ничего не пишет: ни журнала, ни карты, ни отметки.
func TestLoadMapFolder_ConfirmUnchanged(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	s := differ()
	s.source, s.changes, s.theirs.Changes = fileMap, fileChanges, s.base
	arrangeLoad(m, s)

	got, err := uc.LoadMapFolder(identitytest.Admin("a1"), exchange.LoadMapFolderInput{ProjectID: "p1", Slug: "clinic", Confirm: true, Seen: loadSeen})

	require.NoError(t, err)
	require.Equal(t, exchange.PlanUnchanged, got.Case)
	require.Nil(t, got.Loaded)
}

// Файла карты нет: показ называет случай с файлами диска без проверки утилитой, подтверждение — отказ.
func TestLoadMapFolder_Missing(t *testing.T) {
	t.Parallel()
	disk := []exchange.DiskFile{
		{File: exchange.File{Name: "docs/xpm/clinic/map.yaml", Absent: true}},
		{File: exchange.File{Name: "docs/xpm/clinic/map.changes.yaml", Data: fileChanges}, SHA256: "cc"},
	}
	for _, confirm := range []bool{false, true} {
		uc, m := newUC(t)
		m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "clinic"}}, nil).Once()
		m.folders.EXPECT().Files(mock.Anything, "p1", "clinic").Return(disk, nil).Once()

		got, err := uc.LoadMapFolder(identitytest.Admin("a1"), exchange.LoadMapFolderInput{ProjectID: "p1", Slug: "clinic", Confirm: confirm, Seen: loadSeen})

		if confirm {
			require.ErrorIs(t, err, exchange.ErrLoadNotAllowed)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, &exchange.LoadPlanReport{
			Case: exchange.PlanMissing, Files: []exchange.Fingerprint{{Name: "docs/xpm/clinic/map.yaml"}, loadSeen[1]},
			Losses: []exchange.ChangeItem{}, New: []int{}, ChangedInside: []int{}, Transfer: []exchange.ChangeItem{}, Findings: []exchange.Finding{},
		}, got)
	}
}

// Подтверждение не по плану — отказ без записи: диск не тот, что в показе; журналы разошлись; в файлах нет правок
// базы; перенос задевает неразобранную правку.
func TestLoadMapFolder_ConfirmRefused(t *testing.T) {
	t.Parallel()
	moved := exchange.ChangeItem{Ref: "xpm:lane:clinic/b", Op: "перестановка", Before: json.RawMessage(`"a"`), After: json.RawMessage(`null`)}
	tests := []struct {
		name   string
		seen   []exchange.Fingerprint
		change func(s *loadState)
		want   error
	}{
		{"other disk", loadSeen[:1], func(*loadState) {}, exchange.ErrLoadPreviewStale},
		{"diverged", loadSeen, func(s *loadState) { s.base = []exchange.Change{agentChange, ownEdit} }, exchange.ErrJournalDiverged},
		{"the base is ahead", loadSeen, func(s *loadState) {
			s.base, s.theirs.Changes = []exchange.Change{agentChange, ownEdit}, s.base
		}, exchange.ErrLoadNotAllowed},
		{"an element of a pending change", loadSeen, func(s *loadState) {
			s.theirs.Pending = []exchange.ChangeItem{{Ref: renamed.Ref, Op: "удаление"}}
		}, exchange.ErrPendingElementChanged},
		{"a lane of a pending move", loadSeen, func(s *loadState) {
			s.theirs.Pending, s.transfer = []exchange.ChangeItem{{Ref: "xpm:lane:clinic/c", Op: "перестановка"}}, []exchange.ChangeItem{moved}
		}, exchange.ErrPendingOrderChanged},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
			s := differ()
			tc.change(&s)
			arrangeLoad(m, s)

			got, err := uc.LoadMapFolder(identitytest.Admin("a1"), exchange.LoadMapFolderInput{ProjectID: "p1", Slug: "clinic", Confirm: true, Seen: tc.seen})

			require.ErrorIs(t, err, tc.want)
			require.Nil(t, got)
		})
	}
}

// Отказы до плана: без личности и не админу — 403; подтверждение без показа — ErrLoadPreviewStale; карты нет в базе —
// ErrMapNotFound; утилита нашла ошибки — отказ с числом находок в логе; файлы изменились после проверки — показ
// устарел; ошибки портов — как есть.
func TestLoadMapFolder_Refused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	in := exchange.LoadMapFolderInput{ProjectID: "p1", Slug: "clinic"}
	confirm := exchange.LoadMapFolderInput{ProjectID: "p1", Slug: "clinic", Confirm: true, Seen: loadSeen}
	listed := func(m ucMocks) {
		m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "clinic"}}, nil).Once()
	}
	checked := func(m ucMocks) {
		listed(m)
		m.folders.EXPECT().Files(mock.Anything, "p1", "clinic").Return(loadDisk(), nil).Once()
		m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").Return([]exchange.Finding{}, loadFiles(), nil).Once()
	}
	locked := func(m ucMocks) {
		checked(m)
		m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(false, nil).Once()
	}
	read := func(m ucMocks) {
		locked(m)
		m.folders.EXPECT().Files(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(loadDisk(), nil).Once()
	}
	exported := func(m ucMocks) {
		read(m)
		m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(&exchange.Map{Source: baseSource}, nil).Once()
		m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return(baseChanges, nil).Once()
		m.posts.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
		m.findings.EXPECT().Export(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
	}
	journaled := func(m ucMocks) {
		exported(m)
		m.journal.EXPECT().Changes(mock.Anything, "p1", "clinic").Return([]exchange.Change{agentChange}, nil).Once()
	}
	theirs := &exchange.FileJournal{Changes: []exchange.Change{agentChange, theirEdit}, Items: []exchange.ChangeItem{}, Pending: []exchange.ChangeItem{}}
	planned := func(m ucMocks) {
		journaled(m)
		m.journal.EXPECT().FileJournal(mock.Anything, "p1", "clinic", fileChanges).Return(theirs, nil).Once()
		m.planner.EXPECT().LoadDiff(mock.Anything, "clinic", baseSource, fileMap, theirs.Items).Return(&exchange.LoadDiff{}, nil).Once()
	}
	signed := func(m ucMocks) {
		m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	}
	tests := []struct {
		name  string
		ctx   context.Context
		in    exchange.LoadMapFolderInput
		setup func(m ucMocks)
		want  error
	}{
		{"no identity", context.Background(), in, func(ucMocks) {}, &policy.ForbiddenError{}},
		{"client", identitytest.Client("c1"), in, func(ucMocks) {}, &policy.ForbiddenError{}},
		{"confirm without preview", identitytest.Admin("a1"), exchange.LoadMapFolderInput{ProjectID: "p1", Slug: "clinic", Confirm: true}, func(ucMocks) {}, exchange.ErrLoadPreviewStale},
		{"folders", identitytest.Admin("a1"), in, func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return(nil, exchange.ErrNotFound).Once()
		}, exchange.ErrNotFound},
		{"not in the base", identitytest.Admin("a1"), in, func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}}, nil).Once()
		}, exchange.ErrMapNotFound},
		{"disk", identitytest.Admin("a1"), in, func(m ucMocks) {
			listed(m)
			m.folders.EXPECT().Files(mock.Anything, "p1", "clinic").Return(nil, exchange.ErrStrategyUnavailable).Once()
		}, exchange.ErrStrategyUnavailable},
		{"check", identitytest.Admin("a1"), in, func(m ucMocks) {
			listed(m)
			m.folders.EXPECT().Files(mock.Anything, "p1", "clinic").Return(loadDisk(), nil).Once()
			m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").Return(nil, nil, exchange.ErrLayerUtilityFailed).Once()
		}, exchange.ErrLayerUtilityFailed},
		{"signature", identitytest.Admin("a1"), confirm, func(m ucMocks) {
			checked(m)
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("", exchange.ErrNoSignature).Once()
		}, exchange.ErrNoSignature},
		{"lock", identitytest.Admin("a1"), in, func(m ucMocks) {
			checked(m)
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, exchange.ErrMapNotFound).Once()
		}, exchange.ErrMapNotFound},
		{"disk under the lock", identitytest.Admin("a1"), in, func(m ucMocks) {
			locked(m)
			m.folders.EXPECT().Files(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(nil, failure).Once()
		}, failure},
		{"changed after the check", identitytest.Admin("a1"), in, func(m ucMocks) {
			locked(m)
			disk := loadDisk()
			disk[1].Data = []byte("context: 1\n# ещё\n")
			m.folders.EXPECT().Files(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(disk, nil).Once()
		}, exchange.ErrLoadPreviewStale},
		{"map of the base", identitytest.Admin("a1"), in, func(m ucMocks) {
			read(m)
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		}, failure},
		{"journal of the base", identitytest.Admin("a1"), in, func(m ucMocks) {
			exported(m)
			m.journal.EXPECT().Changes(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		}, failure},
		{"journal of the files", identitytest.Admin("a1"), in, func(m ucMocks) {
			journaled(m)
			m.journal.EXPECT().FileJournal(mock.Anything, "p1", "clinic", fileChanges).Return(nil, exchange.ErrInvalidMapFiles).Once()
		}, exchange.ErrInvalidMapFiles},
		{"transfer", identitytest.Admin("a1"), in, func(m ucMocks) {
			journaled(m)
			m.journal.EXPECT().FileJournal(mock.Anything, "p1", "clinic", fileChanges).Return(theirs, nil).Once()
			m.planner.EXPECT().LoadDiff(mock.Anything, "clinic", baseSource, fileMap, theirs.Items).Return(nil, exchange.ErrInvalidMapFiles).Once()
		}, exchange.ErrInvalidMapFiles},
		{"prepare the journal", identitytest.Admin("a1"), confirm, func(m ucMocks) {
			signed(m)
			planned(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", fileChanges).Return(nil, exchange.ErrInvalidMapFiles).Once()
		}, exchange.ErrInvalidMapFiles},
		{"prepare the map", identitytest.Admin("a1"), confirm, func(m ucMocks) {
			signed(m)
			planned(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", fileChanges).Return(func(context.Context) error { return nil }, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", fileMap).Return(nil, exchange.ErrInvalidMapFiles).Once()
		}, exchange.ErrInvalidMapFiles},
		{"prepare the comments", identitytest.Admin("a1"), confirm, func(m ucMocks) {
			signed(m)
			planned(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", fileChanges).Return(func(context.Context) error { return nil }, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", fileMap).Return(func(context.Context) error { return nil }, nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "p1", "clinic", []byte(nil)).Return(nil, exchange.ErrInvalidMapFiles).Once()
		}, exchange.ErrInvalidMapFiles},
		{"prepare the findings", identitytest.Admin("a1"), confirm, func(m ucMocks) {
			signed(m)
			planned(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", fileChanges).Return(func(context.Context) error { return nil }, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", fileMap).Return(func(context.Context) error { return nil }, nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "p1", "clinic", []byte(nil)).Return(func(context.Context) error { return nil }, nil).Once()
			m.findings.EXPECT().PrepareFindings(mock.Anything, "p1", "clinic", []byte(nil)).Return(nil, exchange.ErrInvalidMapFiles).Once()
		}, exchange.ErrInvalidMapFiles},
		{"save the journal", identitytest.Admin("a1"), confirm, func(m ucMocks) {
			signed(m)
			planned(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", fileChanges).Return(func(context.Context) error { return failure }, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", fileMap).Return(func(context.Context) error { return nil }, nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "p1", "clinic", []byte(nil)).Return(func(context.Context) error { return nil }, nil).Once()
			m.findings.EXPECT().PrepareFindings(mock.Anything, "p1", "clinic", []byte(nil)).Return(func(context.Context) error { return nil }, nil).Once()
		}, failure},
		{"save the map", identitytest.Admin("a1"), confirm, func(m ucMocks) {
			signed(m)
			planned(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", fileChanges).Return(func(context.Context) error { return nil }, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", fileMap).Return(func(context.Context) error { return failure }, nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "p1", "clinic", []byte(nil)).Return(func(context.Context) error { return nil }, nil).Once()
			m.findings.EXPECT().PrepareFindings(mock.Anything, "p1", "clinic", []byte(nil)).Return(func(context.Context) error { return nil }, nil).Once()
		}, failure},
		{"save the comments", identitytest.Admin("a1"), confirm, func(m ucMocks) {
			signed(m)
			planned(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", fileChanges).Return(func(context.Context) error { return nil }, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", fileMap).Return(func(context.Context) error { return nil }, nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "p1", "clinic", []byte(nil)).Return(func(context.Context) error { return failure }, nil).Once()
			m.findings.EXPECT().PrepareFindings(mock.Anything, "p1", "clinic", []byte(nil)).Return(func(context.Context) error { return nil }, nil).Once()
		}, failure},
		{"save the findings", identitytest.Admin("a1"), confirm, func(m ucMocks) {
			signed(m)
			planned(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", fileChanges).Return(func(context.Context) error { return nil }, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", fileMap).Return(func(context.Context) error { return nil }, nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "p1", "clinic", []byte(nil)).Return(func(context.Context) error { return nil }, nil).Once()
			m.findings.EXPECT().PrepareFindings(mock.Anything, "p1", "clinic", []byte(nil)).Return(func(context.Context) error { return failure }, nil).Once()
		}, failure},
		{"record the folder", identitytest.Admin("a1"), confirm, func(m ucMocks) {
			signed(m)
			planned(m)
			m.journals.EXPECT().PrepareJournal(mock.Anything, "p1", "clinic", fileChanges).Return(func(context.Context) error { return nil }, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "p1", "clinic", fileMap).Return(func(context.Context) error { return nil }, nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "p1", "clinic", []byte(nil)).Return(func(context.Context) error { return nil }, nil).Once()
			m.findings.EXPECT().PrepareFindings(mock.Anything, "p1", "clinic", []byte(nil)).Return(func(context.Context) error { return nil }, nil).Once()
			m.folders.EXPECT().Reload(mock.Anything, "p1", "clinic", loadFiles(), exchange.Stamp{By: "Аналитик", At: now}).Return(exchange.ErrFilesChanged).Once()
		}, exchange.ErrFilesChanged},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			tc.setup(m)

			got, err := uc.LoadMapFolder(tc.ctx, tc.in)

			var forbidden *policy.ForbiddenError
			if errors.As(tc.want, &forbidden) {
				require.ErrorAs(t, err, &forbidden)
			} else {
				require.ErrorIs(t, err, tc.want)
			}
			require.Nil(t, got)
		})
	}
}

// Отказ утилиты — в логе с картой и числом находок: ответ его причины не несёт.
func TestLoadMapFolder_CheckRefusalLogged(t *testing.T) {
	t.Parallel()
	rec := logtest.Capture()
	uc, m := newLoggedUC(t, rec)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "clinic"}}, nil).Once()
	m.folders.EXPECT().Files(mock.Anything, "p1", "clinic").Return(loadDisk(), nil).Once()
	m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").
		Return([]exchange.Finding{{Code: "XPM-S03", Severity: "error"}}, nil, exchange.ErrLayerCheckFailed).Once()

	_, err := uc.LoadMapFolder(identitytest.Admin("a1"), exchange.LoadMapFolderInput{ProjectID: "p1", Slug: "clinic"})

	require.ErrorIs(t, err, exchange.ErrLayerCheckFailed)
	entry, ok := rec.Find(slog.LevelWarn, "layer check refused the map")
	require.True(t, ok)
	require.Equal(t, []any{"p1", "clinic", json.Number("1")}, []any{entry.Str("project_id"), entry.Str("map"), entry.KV["findings"]})
}
