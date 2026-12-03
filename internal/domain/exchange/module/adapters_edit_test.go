// White-box (package module): адаптеры правки карты поверх настоящих Trusted поставщиков — маппинг полей, транзакция
// вызывающего и каждая ошибка вызываемых методов.
package module

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/user"
	usermocks "git.stit.tech/stit-core-app/backend/internal/domain/user/mocks"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/mapfile"
	xpmmocks "git.stit.tech/stit-core-app/backend/internal/domain/xpm/mocks"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

// Запись в карту — под замком папки в транзакции вызывающего, сверка с диском — и по выгрузке базы: файл, который
// записало приложение, а папка не запомнила, — не изменение; ответ — отметка последней загрузки, загрузки не было —
// nil.
func TestProjectAdapter_BeginWrite(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	disk := []project.MapFile{{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}, {Name: "docs/xpm/clinic/map.changes.yaml", Data: []byte("context: 1\n")}}
	recorded := []project.MapFile{{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 3\n")}, {Name: "docs/xpm/clinic/map.changes.yaml", Absent: true}}
	for _, stamp := range []*project.LoadStamp{{By: "агент", At: at}, nil} {
		a, m := newProjectPorts(t)
		f := &project.MapFolder{ProjectID: "p1", Slug: "clinic", Access: project.AccessEditable, Files: project.Fingerprints(recorded), Loaded: stamp}
		var seen *time.Time
		if stamp != nil {
			seen = &at
		}
		m.folders.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(f, nil).Once()
		m.projects.EXPECT().GetByID(mock.MatchedBy(pgkit.InTx), "p1").Return(acme, nil).Once()
		m.fork.EXPECT().ReadMap(mock.MatchedBy(pgkit.InTx), "/projects/acme", "clinic").Return(disk, nil).Once()
		m.folders.EXPECT().Update(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(f *project.MapFolder) bool {
			return f.Revision == 1 && f.Sync == project.SyncBehind
		})).Return(nil).Once()

		got, err := a.BeginWrite(pgkit.WithTestTx(context.Background()), "p1", "clinic", seen, exchange.MapExport{
			Source: disk[0].Data, Changes: disk[1].Data,
		})

		require.NoError(t, err)
		if stamp == nil {
			require.Nil(t, got)
			continue
		}
		require.Equal(t, &exchange.Stamp{By: "агент", At: at}, got)
	}
}

// Каждая ошибка BeginMapWrite — свой sentinel exchange: нет папки — нет карты в базе; сбой — как есть.
func TestProjectAdapter_BeginWriteErrors(t *testing.T) {
	t.Parallel()
	translated := map[error]error{
		project.ErrNotFound:            exchange.ErrMapNotFound,
		project.ErrInvalidMapFolder:    exchange.ErrMapNotFound,
		project.ErrStrategyUnavailable: exchange.ErrStrategyUnavailable,
		project.ErrOutsideProjects:     exchange.ErrStrategyUnavailable,
		project.ErrStrategyNotFound:    exchange.ErrStrategyUnavailable,
		project.ErrUnreadableMapFile:   exchange.ErrInvalidMapFiles,
		project.ErrReadOnly:            exchange.ErrReadOnly,
		project.ErrFilesChanged:        exchange.ErrFilesDiverged,
		project.ErrStaleView:           exchange.ErrStaleView,
		project.ErrProjectArchived:     exchange.ErrProjectArchived,
	}
	for _, err := range project.TrustedErrors["BeginMapWrite"] {
		want, ok := translated[err]
		require.True(t, ok, "%v has no translation", err)
		got := mapWriteErr(err)
		require.ErrorIs(t, got, want, "%v", err)
		require.NotErrorIs(t, got, err, "%v reaches exchange", err)
	}
	failure := errors.New("db down")
	require.Equal(t, failure, mapWriteErr(failure))

	a, _ := newProjectPorts(t)
	_, err := a.BeginWrite(context.Background(), "p1", "Clinic!", nil, exchange.MapExport{})
	require.ErrorIs(t, err, exchange.ErrMapNotFound)
}

// Запись файлов — под замком папки в транзакции вызывающего: пора ли писать, запись карты, файлов комментариев и
// правок из базы со временем записи и map.md утилиты, перечень отстающих папок по проекту и карте.
func TestProjectAdapter_Files(t *testing.T) {
	t.Parallel()
	a, m := newProjectPorts(t)
	at := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	source, changes, comments := []byte("xpm: 4\n# правка\n"), []byte("context: 1\n"), []byte("comments: []\n")
	findings := []byte("context: 1\nfindings: []\n")
	disk := []project.MapFile{{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}, {Name: "docs/xpm/clinic/map.changes.yaml", Absent: true}}
	behind := &project.MapFolder{
		ProjectID: "p1", Slug: "clinic", Access: project.AccessEditable, Files: project.Fingerprints(disk), Revision: 1, Sync: project.SyncBehind,
	}
	ctx := pgkit.WithTestTx(context.Background())
	m.folders.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(behind, nil).Twice()
	m.projects.EXPECT().GetByID(mock.MatchedBy(pgkit.InTx), "p1").Return(acme, nil).Once()
	m.fork.EXPECT().ReadMap(mock.MatchedBy(pgkit.InTx), "/projects/acme", "clinic").Return(disk, nil).Once()
	m.fork.EXPECT().Sweep(mock.MatchedBy(pgkit.InTx), "/projects/acme", []string{
		"docs/xpm/clinic/map.yaml", "docs/xpm/clinic/map.comments.yaml", "docs/xpm/clinic/map.changes.yaml",
		"docs/xpm/clinic/map.findings.yaml", "docs/xpm/clinic/map.md",
	}, at.Add(-time.Hour)).Return(nil).Once()
	m.fork.EXPECT().Build(mock.MatchedBy(pgkit.InTx), "/projects/acme", "clinic", source).Return([]byte("# правка\n"), nil).Once()
	m.fork.EXPECT().Write(mock.MatchedBy(pgkit.InTx), "/projects/acme", []project.MapFile{
		{Name: "docs/xpm/clinic/map.yaml", Data: source},
		{Name: "docs/xpm/clinic/map.comments.yaml", Data: comments},
		{Name: "docs/xpm/clinic/map.changes.yaml", Data: changes},
		{Name: "docs/xpm/clinic/map.findings.yaml", Data: findings},
		{Name: "docs/xpm/clinic/map.md", Data: []byte("# правка\n")},
	}, project.Fingerprints(disk)).Return(nil).Once()
	m.folders.EXPECT().Update(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(f *project.MapFolder) bool {
		return f.Sync == project.SyncOK && f.WrittenRevision == 1 && f.WrittenAt.Equal(at)
	})).Return(nil).Once()

	due, err := a.BeginFilesWrite(ctx, "p1", "clinic")
	require.NoError(t, err)
	require.True(t, due)
	written, err := a.WriteFiles(ctx, "p1", "clinic", exchange.MapExport{Source: source, Changes: changes, Comments: comments, Findings: findings}, at)
	require.NoError(t, err)
	require.True(t, written)

	m.folders.EXPECT().ListBehind(mock.Anything).Return([]*project.MapFolder{behind}, nil).Once()
	keys, err := a.Behind(context.Background())
	require.NoError(t, err)
	require.Equal(t, []exchange.FolderKey{{ProjectID: "p1", Slug: "clinic"}}, keys)
	failure := errors.New("db down")
	m.folders.EXPECT().ListBehind(mock.Anything).Return(nil, failure).Once()
	_, err = a.Behind(context.Background())
	require.ErrorIs(t, err, failure)
}

// Каждая ошибка записи файлов — свой sentinel exchange: project до exchange не доходит; папка не по образцу — нет
// карты в базе.
func TestProjectAdapter_FilesErrors(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"BeginMapFilesWrite", "WriteMapFiles"} {
		for _, err := range project.TrustedErrors[method] {
			require.NotErrorIs(t, mapWriteErr(err), err, "%s: %v reaches exchange", method, err)
		}
	}
	a, _ := newProjectPorts(t)
	_, err := a.BeginFilesWrite(context.Background(), "p1", "Clinic!")
	require.ErrorIs(t, err, exchange.ErrMapNotFound)
	_, err = a.WriteFiles(context.Background(), "p1", "Clinic!", exchange.MapExport{}, time.Time{})
	require.ErrorIs(t, err, exchange.ErrMapNotFound)
}

// Итог правки проверяется на снимке форка проекта: файл карты и файл правок — из правки, находки — в типах exchange;
// ошибки утилиты в карте — ErrEditCheckFailed вместе с находками.
func TestProjectAdapter_CheckEdit(t *testing.T) {
	t.Parallel()
	a, m := newProjectPorts(t)
	edited := []project.MapFile{
		{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}, {Name: "docs/xpm/clinic/map.changes.yaml", Data: []byte("context: 1\n")},
	}
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(acme, nil).Twice()
	m.fork.EXPECT().CheckEdit(mock.Anything, "/projects/acme", "clinic", edited).Return([]project.Finding{
		{Code: "XPM-W01", Severity: "warning", Message: "нет этапов", File: "map.yaml"},
	}, nil).Once()
	m.fork.EXPECT().CheckEdit(mock.Anything, "/projects/acme", "clinic", edited).Return([]project.Finding{
		{Code: "XPM-S03", Severity: "error", Message: "нет узла 9", File: "map.yaml"},
	}, fmt.Errorf("%w: clinic", project.ErrLayerCheckFailed)).Once()
	ctx := context.Background()

	got, err := a.CheckEdit(ctx, "p1", "clinic", []byte("xpm: 4\n"), []byte("context: 1\n"))
	require.NoError(t, err)
	require.Equal(t, []exchange.Finding{{Code: "XPM-W01", Severity: "warning", Message: "нет этапов", File: "map.yaml"}}, got)

	got, err = a.CheckEdit(ctx, "p1", "clinic", []byte("xpm: 4\n"), []byte("context: 1\n"))
	require.ErrorIs(t, err, exchange.ErrEditCheckFailed)
	require.Equal(t, []exchange.Finding{{Code: "XPM-S03", Severity: "error", Message: "нет узла 9", File: "map.yaml"}}, got)
}

// Каждая ошибка CheckMapEdit — свой sentinel exchange: ошибки утилиты в карте — отказ правки, остальное — как у
// загрузки; сбой — как есть.
func TestProjectAdapter_CheckEditErrors(t *testing.T) {
	t.Parallel()
	translated := map[error]error{
		project.ErrNotFound:              exchange.ErrNotFound,
		project.ErrInvalidMapFolder:      exchange.ErrInvalidMapFiles,
		project.ErrStrategyUnavailable:   exchange.ErrStrategyUnavailable,
		project.ErrOutsideProjects:       exchange.ErrStrategyUnavailable,
		project.ErrStrategyNotFound:      exchange.ErrStrategyUnavailable,
		project.ErrUnreadableMapFile:     exchange.ErrInvalidMapFiles,
		project.ErrFormatVersionMismatch: exchange.ErrFormatVersionMismatch,
		project.ErrLayerCheckFailed:      exchange.ErrEditCheckFailed,
		project.ErrLayerUtilityFailed:    exchange.ErrLayerUtilityFailed,
	}
	for _, err := range project.TrustedErrors["CheckMapEdit"] {
		want, ok := translated[err]
		require.True(t, ok, "%v has no translation", err)
		got := checkEditErr(err)
		require.ErrorIs(t, got, want, "%v", err)
		require.NotErrorIs(t, got, err, "%v reaches exchange", err)
	}
	failure := errors.New("db down")
	require.Equal(t, failure, checkEditErr(failure))
	require.NoError(t, checkEditErr(nil))
}

// tiny — карта в одну дорожку и одну точку по схеме слоя.
const tiny = `xpm: 4
map:
  name: Запись
  modality: как есть
  status: draft
lanes:
  - id: patient
    name: Пациент
    kind: актор
nodes:
  - id: "1"
    type: point
    lane: patient
    name: Звонок
`

// Правка карты через xpm.Trusted: элементы и перенос — в типах exchange, запись карты после правки — возвращённой
// Save в транзакции вызывающего.
func TestMapsAdapter_EditMap(t *testing.T) {
	t.Parallel()
	repo := xpmmocks.NewMockMapRepository(t)
	a := newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: mapfile.New()}))
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{ProjectID: "p1", Slug: "clinic", Source: []byte(tiny)}, nil).Once()
	repo.EXPECT().Save(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(m *xpm.Map) bool {
		return m.Slug == "clinic" && m.Name == "Запись" && string(m.Source) == tiny+"    note: со слов\n"
	})).Return(nil).Once()

	got, err := a.EditMap(context.Background(), exchange.MapEditInput{
		ProjectID: "p1", Slug: "clinic", Action: "edit", Ref: "xpm:point:clinic/1", Field: "note", Value: json.RawMessage(`"со слов"`),
		Journal: []exchange.ChangeItem{{Ref: "xpm:map:clinic", Op: "добавление", After: json.RawMessage(`{"name":"Запись","modality":"как есть","status":"draft"}`)}},
		Taken:   []string{"xpm:map:clinic"},
	})

	require.NoError(t, err)
	require.Equal(t, []exchange.ChangeItem{{Ref: "xpm:point:clinic/1", Field: "note", Op: "добавление", After: json.RawMessage(`"со слов"`)}}, got.Items)
	require.Equal(t, []string{"xpm:lane:clinic/patient", "xpm:point:clinic/1"}, []string{got.Pull[0].Ref, got.Pull[1].Ref},
		"the journal has the passport only: the rest is pulled")
	require.Equal(t, tiny+"    note: со слов\n", string(got.Source), "the map file after the edit")
	require.NoError(t, got.Save(pgkit.WithTestTx(context.Background())))
}

// Отмена через xpm.Trusted: элементы отменяемой правки — в типах xpm, ответ — обратные элементы.
func TestMapsAdapter_EditMap_Undo(t *testing.T) {
	t.Parallel()
	repo := xpmmocks.NewMockMapRepository(t)
	a := newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: mapfile.New()}))
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{ProjectID: "p1", Slug: "clinic", Source: []byte(tiny)}, nil).Once()

	got, err := a.EditMap(context.Background(), exchange.MapEditInput{
		ProjectID: "p1", Slug: "clinic", Action: "undo", Ref: "xpm:map:clinic", Value: json.RawMessage(`2`),
		Undo: []exchange.ChangeItem{{
			Ref: "xpm:point:clinic/1", Field: "name", Op: "изменение", Before: json.RawMessage(`"Звонок в клинику"`), After: json.RawMessage(`"Звонок"`),
		}},
	})

	require.NoError(t, err)
	require.Equal(t, []exchange.ChangeItem{{
		Ref: "xpm:point:clinic/1", Field: "name", Op: "изменение", Before: json.RawMessage(`"Звонок"`), After: json.RawMessage(`"Звонок в клинику"`),
	}}, got.Items)
}

// Отмена разбора через xpm.Trusted: действующие правки без разбора — в типах xpm, ответ — элементы, которые ставят по
// ним карту.
func TestMapsAdapter_EditMap_Restore(t *testing.T) {
	t.Parallel()
	repo := xpmmocks.NewMockMapRepository(t)
	a := newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: mapfile.New()}))
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{ProjectID: "p1", Slug: "clinic", Source: []byte(tiny)}, nil).Once()

	got, err := a.EditMap(context.Background(), exchange.MapEditInput{
		ProjectID: "p1", Slug: "clinic", Action: "undo", Ref: "xpm:map:clinic", Value: json.RawMessage(`2`),
		Restore: []exchange.ChangeItem{{
			Ref: "xpm:point:clinic/1", Op: "добавление", After: json.RawMessage(`{"id":"1","type":"point","lane":"patient","name":"Звонок в клинику"}`),
		}},
	})

	require.NoError(t, err)
	require.Equal(t, []exchange.ChangeItem{{
		Ref: "xpm:point:clinic/1", Field: "name", Op: "изменение", Before: json.RawMessage(`"Звонок"`), After: json.RawMessage(`"Звонок в клинику"`),
	}}, got.Items)
}

// Каждая ошибка EditMap и SaveMap — свой sentinel exchange; почему карта не по схеме и кто ссылается — в тексте для
// лога; сбой — как есть.
func TestMapsAdapter_EditErrors(t *testing.T) {
	t.Parallel()
	translated := map[error]error{
		xpm.ErrNotFound:              exchange.ErrMapNotFound,
		xpm.ErrInvalidMap:            exchange.ErrInvalidResult,
		xpm.ErrBrokenReference:       exchange.ErrBrokenReference,
		xpm.ErrFormatVersionMismatch: exchange.ErrFormatVersionMismatch,
		xpm.ErrInvalidEdit:           exchange.ErrInvalidEdit,
		xpm.ErrElementNotFound:       exchange.ErrElementNotFound,
		xpm.ErrIDTaken:               exchange.ErrIDTaken,
		xpm.ErrNothingChanged:        exchange.ErrNothingChanged,
		xpm.ErrMapStable:             exchange.ErrMapStable,
		xpm.ErrLinkExists:            exchange.ErrLinkExists,
		xpm.ErrElementChanged:        exchange.ErrElementChanged,
	}
	for _, method := range []string{"EditMap", "SaveMap", "PlanView", "Values"} {
		for _, err := range xpm.TrustedErrors[method] {
			want, ok := translated[err]
			require.True(t, ok, "%s: %v has no translation", method, err)
			got := mapEditErr(err)
			require.ErrorIs(t, got, want, "%s: %v", method, err)
			require.NotErrorIs(t, got, err, "%s: %v reaches exchange", method, err)
		}
	}
	failure := errors.New("db down")
	require.Equal(t, failure, mapEditErr(failure))
	require.NoError(t, mapEditErr(nil))
	broken := mapEditErr(fmt.Errorf("%w: zone z2: no node 17", xpm.ErrBrokenReference))
	require.ErrorContains(t, broken, "zone z2: no node 17", "who refers stays for the log")

	repo := xpmmocks.NewMockMapRepository(t)
	a := newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: mapfile.New()}))
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, xpm.ErrNotFound).Once()
	_, err := a.EditMap(context.Background(), exchange.MapEditInput{ProjectID: "p1", Slug: "clinic"})
	require.ErrorIs(t, err, exchange.ErrMapNotFound)
}

// Своя последняя правка — разбор: действие и действующие правки после его отмены — в типах exchange.
func TestJournalsAdapter_Replay_OwnDecision(t *testing.T) {
	t.Parallel()
	a, repo, _ := newJournalsPorts(t)
	incoming := journal.Item{Ref: "xpm:point:clinic/1", Field: "name", Op: journal.OpChange, Before: json.RawMessage(`"a"`), After: json.RawMessage(`"b"`)}
	added := journal.Item{Ref: "xpm:point:clinic/1", Op: journal.OpAdd, After: json.RawMessage(`{"id":"1","name":"a"}`)}
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&journal.Journal{ID: "j1", Slug: "clinic", Changes: []journal.Change{
		{N: 1, At: "2026-01-01T12:00:00Z", By: "агент", Action: "pull", Refs: []string{added.Ref}, Items: []journal.Item{added}},
		{
			N: 2, At: "2026-01-01T12:01:00Z", By: "Врач", Action: "edit", Refs: []string{incoming.Ref}, Items: []journal.Item{incoming},
			State: journal.StateConfirmed, Decided: &journal.Decision{N: 3, By: "Аналитик", At: "2026-01-01T12:02:00Z"},
		},
		{N: 3, At: "2026-01-01T12:02:00Z", By: "Аналитик", Action: "confirm", Refs: []string{incoming.Ref}, Items: []journal.Item{incoming}},
	}}, nil).Once()

	got, err := a.Replay(context.Background(), "p1", "clinic", "Аналитик", 3)

	require.NoError(t, err)
	pulled := exchange.ChangeItem{Ref: added.Ref, Op: "добавление", After: added.After}
	confirmed := exchange.ChangeItem{Ref: incoming.Ref, Field: "name", Op: "изменение", Before: incoming.Before, After: incoming.After}
	require.Equal(t, &exchange.OwnChange{
		N: 3, Action: "confirm", Items: []exchange.ChangeItem{confirmed}, Restore: []exchange.ChangeItem{pulled},
	}, got.Own)
	require.Equal(t, []exchange.ChangeItem{pulled, confirmed}, got.Items)
}

// Журнал на запись через journal.Trusted: элементы действующих правок, адреса журнала и своя последняя правка, правка
// по ключу запроса (нет — nil) и записанные правки — в типах exchange, ответ — последняя.
func TestJournalsAdapter_Write(t *testing.T) {
	t.Parallel()
	a, repo, codec := newJournalsPorts(t)
	rename := journal.Item{Ref: "xpm:point:clinic/1", Field: "name", Op: journal.OpChange, Before: json.RawMessage(`"a"`), After: json.RawMessage(`"b"`)}
	stored := &journal.Journal{ID: "j1", ProjectID: "p1", Slug: "clinic", Source: []byte("context: 1\n"), Changes: []journal.Change{
		{N: 1, At: "2026-01-01T12:00:00Z", By: "Аналитик", Action: "edit", Refs: []string{rename.Ref}, Items: []journal.Item{rename}},
	}}
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(stored, nil).Times(5)
	repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(1, "h1", nil).Once()
	ctx := context.Background()

	file, err := a.File(ctx, "p1", "clinic")
	require.NoError(t, err)
	require.Equal(t, stored.Source, file)

	others, err := a.Replay(ctx, "p1", "clinic", "Врач", 1)
	require.NoError(t, err)
	require.Nil(t, others.Own, "no own edits")
	require.Nil(t, others.View, "the author saw the last version")
	seen, err := a.Replay(ctx, "p1", "clinic", "Врач", 0)
	require.NoError(t, err)
	require.Equal(t, []exchange.ChangeItem{}, seen.View, "the map the author saw: before the first change")

	replay, err := a.Replay(ctx, "p1", "clinic", "Аналитик", 1)
	require.NoError(t, err)
	item := exchange.ChangeItem{Ref: rename.Ref, Field: "name", Op: "изменение", Before: rename.Before, After: rename.After}
	require.Equal(t, &exchange.Replay{
		Items: []exchange.ChangeItem{item}, Refs: []string{rename.Ref},
		Own:     &exchange.OwnChange{N: 1, Action: "edit", Items: []exchange.ChangeItem{item}, Restore: []exchange.ChangeItem{}},
		Version: 1,
	}, replay)
	done, err := a.Recorded(ctx, "p1", "clinic", "r1", "h1")
	require.NoError(t, err)
	require.Equal(t, &exchange.EditMapOutput{
		N: 1, By: "Аналитик", At: "2026-01-01T12:00:00Z", Items: []exchange.PlacedItem{{ChangeItem: item}}, Version: 1, Replayed: true,
	}, done)

	repo.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(stored, nil).Once()
	repo.EXPECT().Request(mock.MatchedBy(pgkit.InTx), "j1", "r2").Return(0, "", journal.ErrNotFound).Once()
	codec.EXPECT().Append(mock.Anything, "xpm:map:clinic", mock.Anything).Return([]byte("appended"), nil).Once()
	repo.EXPECT().Append(mock.MatchedBy(pgkit.InTx), stored, mock.MatchedBy(func(c []journal.Change) bool {
		return len(c) == 2 && c[0].Action == "pull" && c[1].By == "Аналитик" && c[1].Items[0].Field == "note" &&
			c[1].Items[0].Op == journal.OpRemove && string(c[1].Items[0].Before) == `"x"`
	}), "r2", "h2").Return(nil).Once()

	got, err := a.Record(pgkit.WithTestTx(ctx), exchange.RecordInput{ProjectID: "p1", Slug: "clinic", Expected: 1, RequestID: "r2", Hash: "h2", Drafts: []exchange.Draft{
		{At: "2026-01-01T12:00:00Z", By: "агент", Action: "pull", Items: []exchange.ChangeItem{{Ref: "xpm:lane:clinic/patient", Op: "добавление", After: json.RawMessage(`{"id":"patient"}`)}}},
		{At: "2026-01-01T12:01:00Z", By: "Аналитик", Action: "edit", Items: []exchange.ChangeItem{{Ref: "xpm:point:clinic/1", Field: "note", Op: "удаление", Before: json.RawMessage(`"x"`)}}},
	}})

	require.NoError(t, err)
	require.Equal(t, &exchange.EditMapOutput{
		N: 3, By: "Аналитик", At: "2026-01-01T12:01:00Z", Version: 3, Items: []exchange.PlacedItem{{
			ChangeItem: exchange.ChangeItem{Ref: "xpm:point:clinic/1", Field: "note", Op: "удаление", Before: json.RawMessage(`"x"`)},
		}},
	}, got)
}

// Каждая ошибка записи журнала — свой sentinel exchange: нет журнала — нет карты в базе; правки по ключу нет — nil;
// сбой — как есть.
func TestJournalsAdapter_WriteErrors(t *testing.T) {
	t.Parallel()
	translated := map[error]error{
		journal.ErrNotFound:              exchange.ErrMapNotFound,
		journal.ErrVersionAhead:          exchange.ErrVersionAhead,
		journal.ErrChangeNotFound:        exchange.ErrChangeNotFound,
		journal.ErrAlreadyDecided:        exchange.ErrChangeDecided,
		journal.ErrNotPending:            exchange.ErrChangeNotPending,
		journal.ErrLocked:                exchange.ErrElementLocked,
		journal.ErrInvalidChange:         exchange.ErrInvalidEdit,
		journal.ErrInvalidJournal:        exchange.ErrInvalidMapFiles,
		journal.ErrFormatVersionMismatch: exchange.ErrFormatVersionMismatch,
		journal.ErrRequestReused:         exchange.ErrRequestReused,
	}
	for _, method := range []string{"Record", "Replay", "Journal", "Recorded", "Collides", "Decide"} {
		for _, err := range journal.TrustedErrors[method] {
			want, ok := translated[err]
			require.True(t, ok, "%s: %v has no translation", method, err)
			got := mapWriterErr(err)
			require.ErrorIs(t, got, want, "%s: %v", method, err)
			require.NotErrorIs(t, got, err, "%s: %v reaches exchange", method, err)
		}
	}
	failure := errors.New("db down")
	require.Equal(t, failure, mapWriterErr(failure))
	require.Equal(t, []error{journal.ErrNotFound, journal.ErrRequestReused}, journal.TrustedErrors["Recorded"])

	a, repo, _ := newJournalsPorts(t)
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, journal.ErrNotFound).Times(4)
	repo.EXPECT().Get(mock.Anything, "p2", "clinic").Return(nil, failure).Once()
	repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(nil, journal.ErrNotFound).Twice()
	ctx := context.Background()
	_, err := a.Replay(ctx, "p1", "clinic", "Аналитик", 0)
	require.ErrorIs(t, err, exchange.ErrMapNotFound)
	_, err = a.Collides(ctx, "p1", "clinic", 0, nil)
	require.ErrorIs(t, err, exchange.ErrMapNotFound)
	_, err = a.Decide(ctx, exchange.DecideInput{ProjectID: "p1", Slug: "clinic", N: 1, Drafts: []exchange.Draft{{Action: "reject"}}})
	require.ErrorIs(t, err, exchange.ErrMapNotFound)
	_, err = a.File(ctx, "p1", "clinic")
	require.ErrorIs(t, err, exchange.ErrMapNotFound)
	done, err := a.Recorded(ctx, "p1", "clinic", "r1", "h1")
	require.NoError(t, err)
	require.Nil(t, done, "no journal: the request is not recorded")
	_, err = a.Recorded(ctx, "p2", "clinic", "r1", "h1")
	require.ErrorIs(t, err, failure)
	repo.EXPECT().Get(mock.Anything, "p3", "clinic").Return(&journal.Journal{ID: "j3", Changes: []journal.Change{{N: 1}}}, nil).Once()
	repo.EXPECT().Request(mock.Anything, "j3", "r1").Return(1, "h0", nil).Once()
	_, err = a.Recorded(ctx, "p3", "clinic", "r1", "h1")
	require.ErrorIs(t, err, exchange.ErrRequestReused, "the key went to another body")
	require.NotErrorIs(t, err, journal.ErrRequestReused)
	_, err = a.Record(ctx, exchange.RecordInput{ProjectID: "p1", Slug: "clinic", Drafts: []exchange.Draft{{Action: "edit"}}})
	require.ErrorIs(t, err, exchange.ErrMapNotFound)
}

// Подпись правки — имя учётной записи; учётной записи нет — ErrNoSignature, сбой — как есть.
func TestUsersAdapter_Name(t *testing.T) {
	t.Parallel()
	repo := usermocks.NewMockRepository(t)
	a := newUsersAdapter(user.NewTrusted(user.TrustedDeps{Repo: repo}))
	failure := errors.New("db down")
	repo.EXPECT().GetByID(mock.Anything, "a1").Return(&user.User{ID: "a1", Name: "Аналитик"}, nil).Once()
	repo.EXPECT().GetByID(mock.Anything, "a2").Return(nil, user.ErrNotFound).Once()
	repo.EXPECT().GetByID(mock.Anything, "a3").Return(nil, failure).Once()
	ctx := context.Background()

	name, err := a.Name(ctx, "a1")
	require.NoError(t, err)
	require.Equal(t, "Аналитик", name)
	_, err = a.Name(ctx, "a2")
	require.ErrorIs(t, err, exchange.ErrNoSignature)
	require.Equal(t, []error{user.ErrNotFound}, user.TrustedErrors["LookupByID"])
	_, err = a.Name(ctx, "a3")
	require.ErrorIs(t, err, failure)
}
