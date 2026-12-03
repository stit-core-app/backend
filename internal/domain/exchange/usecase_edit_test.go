package exchange_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/logtest"
)

const (
	requestID = "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0b"
	// addHash и undoHash — отпечатки тел addPoint и отмены правки 5: sha256 действия, адреса, поля и значения в
	// кавычках Go; отпечаток хранится у ключа, и правило его счёта — контракт с базой.
	addHash  = "7247a0b91fc426ffc42aa379357d3e13ac0bdf35db460754bc57ae6e8ad8f460"
	undoHash = "b0c46f1065494dc2cfc3dcd9e6aa5682f12c07e584d4f0abf34409f3ef1ff57a"
)

var (
	seen     = time.Date(2025, 12, 31, 9, 0, 0, 0, time.UTC)
	loadedAt = time.Date(2025, 12, 31, 8, 30, 0, 0, time.FixedZone("MSK", 3*3600))
	addPoint = exchange.EditMapInput{
		ProjectID: "p1", Slug: "clinic", Action: "add", Ref: "xpm:point:clinic", Value: json.RawMessage(`{"lane":"patient","name":"Звонок"}`),
		Expected: 4, Seen: &seen, RequestID: requestID,
	}
	pulled   = []exchange.ChangeItem{{Ref: "xpm:lane:clinic/patient", Op: "добавление", After: json.RawMessage(`{"id":"patient"}`)}}
	added    = []exchange.ChangeItem{{Ref: "xpm:point:clinic/18", Op: "добавление", After: json.RawMessage(`{"id":"18"}`)}}
	replayed = &exchange.Replay{
		Items: []exchange.ChangeItem{{Ref: "xpm:map:clinic", Op: "добавление"}}, Refs: []string{"xpm:map:clinic"}, Version: 4,
	}
	edited = []byte("xpm: 4\n# правка\n")
)

// placedOf — элементы правки без мест на карте: их ставит ответ правки.
func placedOf(items ...exchange.ChangeItem) []exchange.PlacedItem {
	out := make([]exchange.PlacedItem, len(items))
	for i, it := range items {
		out[i] = exchange.PlacedItem{ChangeItem: it}
	}
	return out
}

// arrangePlaced — места элементов items ответа: действующая правка — из журнала, значения — с карты сейчас.
func arrangePlaced(m ucMocks, items []exchange.ChangeItem) {
	m.journal.EXPECT().Placed(mock.Anything, "p1", "clinic", items).Return(placedOf(items...), nil).Once()
	m.mapRead.EXPECT().Values(mock.Anything, "p1", "clinic", items).Return(make([]json.RawMessage, len(items)), nil).Once()
}

// arrangeLock — замок папки правки и выгрузка базы под ним: карта baseSource и файл правок baseChanges для сверки с
// диском.
func arrangeLock(m ucMocks) {
	lock := m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(true, nil).Once()
	m.mapRead.EXPECT().Map(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(&exchange.Map{Source: baseSource}, nil).Once().NotBefore(lock)
	m.changes.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(baseChanges, nil).Once().NotBefore(lock)
	m.posts.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(nil, nil).Once().NotBefore(lock)
	m.findings.EXPECT().Export(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(nil, nil).Once().NotBefore(lock)
}

// arrangeCheck — итог правки на снимке форка: файл правок журнала после записи и проверка утилитой слоя без ошибок.
func arrangeCheck(m ucMocks) {
	m.changes.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return([]byte("context: 1\n"), nil).Once()
	m.strategy.EXPECT().CheckEdit(mock.MatchedBy(pgkit.InTx), "p1", "clinic", edited, []byte("context: 1\n")).
		Return([]exchange.Finding{{Code: "XPM-W01", Severity: "warning"}}, nil).Once()
}

// arrangeEdit — правка до записи в журнал: подпись, замок папки с отметкой загрузки, журнал для сборки и расчёт правки
// с переносом; saved — сколько раз позвали запись карты (только в транзакции).
func arrangeEdit(t *testing.T, m ucMocks, saved *int) {
	t.Helper()
	m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	arrangeLock(m)
	m.folders.EXPECT().BeginWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(&exchange.Stamp{By: "агент", At: loadedAt}, nil).Once()
	m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
	m.changes.EXPECT().Replay(mock.MatchedBy(pgkit.InTx), "p1", "clinic", "Аналитик", 4).Return(replayed, nil).Once()
	m.editor.EXPECT().EditMap(mock.MatchedBy(pgkit.InTx), exchange.MapEditInput{
		ProjectID: "p1", Slug: "clinic", Action: "add", Ref: "xpm:point:clinic", Value: addPoint.Value,
		Journal: replayed.Items, Taken: replayed.Refs,
	}).Return(&exchange.MapEdit{Pull: pulled, Items: added, Source: edited, Save: saveIn(t, saved)}, nil).Once()
}

// Правка человека: перенос с подписью и временем загрузки, за ним правка с именем учётной записи и временем часов —
// одной записью в журнал с ожидаемой версией и ключом запроса; итог проверен утилитой слоя на снимке с картой и
// журналом правки, карта ложится в базу в той же транзакции. После записи файлы карты догоняют базу своей
// транзакцией, даже если клиент оборвал запрос.
func TestEditMap(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	saved := 0
	arrangeEdit(t, m, &saved)
	want := &exchange.EditMapOutput{N: 6, Items: placedOf(added...), Version: 6}
	m.changes.EXPECT().Record(mock.MatchedBy(pgkit.InTx), exchange.RecordInput{
		ProjectID: "p1", Slug: "clinic", Expected: 4, RequestID: requestID, Hash: addHash, Drafts: []exchange.Draft{
			{At: "2025-12-31T05:30:00Z", By: "агент", Action: "pull", Items: pulled},
			{At: "2026-01-01T12:00:00Z", By: "Аналитик", Action: "add", Items: added},
		},
	}).Return(want, nil).Once()
	ctx, cancel := context.WithCancel(identitytest.Admin("a1"))
	m.changes.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return([]byte("context: 1\n"), nil).Once()
	m.strategy.EXPECT().CheckEdit(mock.MatchedBy(pgkit.InTx), "p1", "clinic", edited, []byte("context: 1\n")).Return(nil, nil).Once().
		Run(func(mock.Arguments) { cancel() })
	alive := mock.MatchedBy(func(ctx context.Context) bool { return pgkit.InTx(ctx) && ctx.Err() == nil })
	begin := m.folders.EXPECT().BeginFilesWrite(alive, "p1", "clinic").Return(true, nil).Once()
	m.mapRead.EXPECT().Map(alive, "p1", "clinic").Return(&exchange.Map{Source: edited}, nil).Once().NotBefore(begin)
	m.changes.EXPECT().File(alive, "p1", "clinic").Return([]byte("context: 1\n# правка\n"), nil).Once().NotBefore(begin)
	m.posts.EXPECT().File(alive, "p1", "clinic").Return(nil, nil).Once().NotBefore(begin)
	m.findings.EXPECT().Export(alive, "p1", "clinic").Return(nil, nil).Once().NotBefore(begin)
	m.folders.EXPECT().WriteFiles(alive, "p1", "clinic", exchange.MapExport{Source: edited, Changes: []byte("context: 1\n# правка\n")}, now).Return(true, nil).Once()
	arrangePlaced(m, added)

	got, err := uc.EditMap(ctx, addPoint)

	require.NoError(t, err)
	require.Same(t, want, got)
	require.Equal(t, 1, saved)
}

// Журнал объясняет карту — переноса нет: в журнал ложится одна правка; файлы, которые не отстают от базы, не пишутся.
func TestEditMap_NoPull(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	saved := 0
	m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	arrangeLock(m)
	m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(nil, nil).Once()
	m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
	m.changes.EXPECT().Replay(mock.Anything, "p1", "clinic", "Аналитик", 4).Return(replayed, nil).Once()
	m.editor.EXPECT().EditMap(mock.Anything, mock.Anything).Return(&exchange.MapEdit{
		Pull: []exchange.ChangeItem{}, Items: added, Source: edited, Save: saveIn(t, &saved),
	}, nil).Once()
	want := &exchange.EditMapOutput{N: 5, Items: placedOf(added...), Version: 5}
	m.changes.EXPECT().Record(mock.Anything, mock.MatchedBy(func(in exchange.RecordInput) bool {
		return len(in.Drafts) == 1 && in.Drafts[0].Action == "add" && in.Drafts[0].By == "Аналитик"
	})).Return(want, nil).Once()
	arrangeCheck(m)
	m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
	arrangePlaced(m, added)

	got, err := uc.EditMap(identitytest.Admin("a1"), addPoint)

	require.NoError(t, err)
	require.Same(t, want, got)
	require.Equal(t, 1, saved)
}

// Повтор ключа запроса отдаёт записанную правку до подписи, замка и расчёта; повтор, который журнал узнал под замком,
// карту не пишет.
func TestEditMap_Replayed(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	done := &exchange.EditMapOutput{N: 6, Items: placedOf(added...), Version: 8, Replayed: true}
	m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(done, nil).Once()
	arrangePlaced(m, added)

	got, err := uc.EditMap(identitytest.Admin("a1"), addPoint)

	require.NoError(t, err)
	require.Same(t, done, got)

	uc, m = newUC(t)
	saved := 0
	arrangeEdit(t, m, &saved)
	m.changes.EXPECT().Record(mock.Anything, mock.Anything).Return(done, nil).Once()
	arrangePlaced(m, added)

	got, err = uc.EditMap(identitytest.Admin("a1"), addPoint)

	require.NoError(t, err)
	require.Same(t, done, got)
	require.Zero(t, saved, "the map of the first request stays")
}

// Повтор ключа, который ждал замок папки, пока писал первый запрос: до замка правки ещё нет, под замком она уже в
// журнале — ответ отдаёт её без расчёта по карте, где правка уже есть, и без записи.
func TestEditMap_ReplayedUnderLock(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	done := &exchange.EditMapOutput{N: 6, Items: placedOf(added...), Version: 6, Replayed: true}
	m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	arrangeLock(m)
	m.folders.EXPECT().BeginWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(nil, nil).Once()
	m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, addHash).Return(done, nil).Once()
	arrangePlaced(m, added)

	got, err := uc.EditMap(identitytest.Admin("a1"), addPoint)

	require.NoError(t, err)
	require.Same(t, done, got)
}

// Отпечаток тела у ключа: те же действие, адрес, поле и значение с другими пробелами разметки — тот же отпечаток и
// повтор; другое значение, поле, адрес или действие — другой отпечаток, и ключ, отданный другой правке, — отказ
// ErrRequestReused.
func TestEditMap_BodyHash(t *testing.T) {
	t.Parallel()
	done := &exchange.EditMapOutput{N: 6, Items: placedOf(added...), Version: 6, Replayed: true}
	spaced := addPoint
	spaced.Value = json.RawMessage("{ \"lane\": \"patient\",\n \"name\": \"Звонок\" }")
	uc, m := newUC(t)
	m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(done, nil).Once()
	arrangePlaced(m, added)

	got, err := uc.EditMap(identitytest.Admin("a1"), spaced)

	require.NoError(t, err)
	require.Same(t, done, got)

	for name, change := range map[string]func(in *exchange.EditMapInput){
		"value": func(in *exchange.EditMapInput) {
			in.Value = json.RawMessage(`{"lane":"patient","name":"Звонок врачу"}`)
		},
		"field":  func(in *exchange.EditMapInput) { in.Field = "note" },
		"ref":    func(in *exchange.EditMapInput) { in.Ref = "xpm:event:clinic" },
		"action": func(in *exchange.EditMapInput) { in.Action = "edit" },
	} {
		other := addPoint
		change(&other)
		uc, m := newUC(t)
		m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, mock.MatchedBy(func(hash string) bool {
			return len(hash) == 64 && hash != addHash
		})).Return(nil, exchange.ErrRequestReused).Once()

		got, err := uc.EditMap(identitytest.Admin("a1"), other)

		require.ErrorIs(t, err, exchange.ErrRequestReused, name)
		require.Nil(t, got, name)
	}
}

// Версия, которую видел автор, больше версии журнала — такой карты не было: 409 до расчёта правки.
func TestEditMap_VersionAhead(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	arrangeLock(m)
	m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(nil, nil).Once()
	m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
	behind := *replayed
	behind.Version = 3
	m.changes.EXPECT().Replay(mock.Anything, "p1", "clinic", "Аналитик", 4).Return(&behind, nil).Once()

	got, err := uc.EditMap(identitytest.Admin("a1"), addPoint)

	require.ErrorIs(t, err, exchange.ErrVersionAhead)
	require.Nil(t, got)
}

// Не админ и запрос без личности — отказ до портов; агент — свой отказ: правки агента разобрать ещё негде; ключ
// запроса не UUID — отказ до журнала.
func TestEditMap_Refused(t *testing.T) {
	t.Parallel()
	for _, ctx := range []context.Context{identitytest.Client("u1"), context.Background()} {
		uc, _ := newUC(t)
		_, err := uc.EditMap(ctx, addPoint)
		var forbidden *policy.ForbiddenError
		require.ErrorAs(t, err, &forbidden)
	}
	uc, _ := newUC(t)
	_, err := uc.EditMap(identitytest.With(identity.Identity{UserID: "a1", Role: identity.RoleAdmin, Agent: true}), addPoint)
	require.ErrorIs(t, err, exchange.ErrAgentEditsDisabled)

	bad := addPoint
	bad.RequestID = "r1"
	_, err = uc.EditMap(identitytest.Admin("a1"), bad)
	require.ErrorIs(t, err, exchange.ErrInvalidRequestID)
}

// Ошибка любого шага — ошибка правки: подпись, замок папки, выгрузка базы, сверка папки, журнал, расчёт, запись в
// журнал, файл правок, проверка итога утилитой слоя и запись карты.
func TestEditMap_Fails(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	tests := []struct {
		name    string
		arrange func(t *testing.T, m ucMocks)
		want    error
	}{
		{"recorded", func(_ *testing.T, m ucMocks) {
			m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, failure).Once()
		}, failure},
		{"signature", func(_ *testing.T, m ucMocks) {
			m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("", exchange.ErrNoSignature).Once()
		}, exchange.ErrNoSignature},
		{"lock", func(_ *testing.T, m ucMocks) {
			m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
			m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(false, exchange.ErrMapNotFound).Once()
		}, exchange.ErrMapNotFound},
		{"map of the base", func(_ *testing.T, m ucMocks) {
			m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
			m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(true, nil).Once()
			m.mapRead.EXPECT().Map(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(nil, failure).Once()
		}, failure},
		{"changes of the base", func(_ *testing.T, m ucMocks) {
			m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
			m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(true, nil).Once()
			m.mapRead.EXPECT().Map(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(&exchange.Map{Source: baseSource}, nil).Once()
			m.changes.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(nil, failure).Once()
		}, failure},
		{"folder", func(_ *testing.T, m ucMocks) {
			m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
			arrangeLock(m)
			m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(nil, exchange.ErrStaleView).Once()
		}, exchange.ErrStaleView},
		{"recorded under the lock", func(_ *testing.T, m ucMocks) {
			m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
			arrangeLock(m)
			m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(nil, nil).Once()
			m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, addHash).Return(nil, failure).Once()
		}, failure},
		{"journal", func(_ *testing.T, m ucMocks) {
			m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
			arrangeLock(m)
			m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(nil, nil).Once()
			m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
			m.changes.EXPECT().Replay(mock.Anything, "p1", "clinic", "Аналитик", 4).Return(nil, failure).Once()
		}, failure},
		{"edit", func(_ *testing.T, m ucMocks) {
			m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
			arrangeLock(m)
			m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(nil, nil).Once()
			m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
			m.changes.EXPECT().Replay(mock.Anything, "p1", "clinic", "Аналитик", 4).Return(replayed, nil).Once()
			m.editor.EXPECT().EditMap(mock.Anything, mock.Anything).Return(nil, exchange.ErrBrokenReference).Once()
		}, exchange.ErrBrokenReference},
		{"record", func(t *testing.T, m ucMocks) {
			saved := 0
			arrangeEdit(t, m, &saved)
			m.changes.EXPECT().Record(mock.Anything, mock.Anything).Return(nil, exchange.ErrVersionAhead).Once()
		}, exchange.ErrVersionAhead},
		{"changes file", func(t *testing.T, m ucMocks) {
			saved := 0
			arrangeEdit(t, m, &saved)
			m.changes.EXPECT().Record(mock.Anything, mock.Anything).Return(&exchange.EditMapOutput{N: 6, Version: 6}, nil).Once()
			m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, exchange.ErrMapNotFound).Once()
		}, exchange.ErrMapNotFound},
		{"layer check", func(t *testing.T, m ucMocks) {
			saved := 0
			arrangeEdit(t, m, &saved)
			m.changes.EXPECT().Record(mock.Anything, mock.Anything).Return(&exchange.EditMapOutput{N: 6, Version: 6}, nil).Once()
			m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return([]byte("context: 1\n"), nil).Once()
			m.strategy.EXPECT().CheckEdit(mock.Anything, "p1", "clinic", edited, []byte("context: 1\n")).Return([]exchange.Finding{
				{Code: "XPM-S03", Severity: "error"}, {Code: "XPM-W01", Severity: "warning"},
			}, exchange.ErrEditCheckFailed).Once()
		}, exchange.ErrEditCheckFailed},
		{"utility", func(t *testing.T, m ucMocks) {
			saved := 0
			arrangeEdit(t, m, &saved)
			m.changes.EXPECT().Record(mock.Anything, mock.Anything).Return(&exchange.EditMapOutput{N: 6, Version: 6}, nil).Once()
			m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return([]byte("context: 1\n"), nil).Once()
			m.strategy.EXPECT().CheckEdit(mock.Anything, "p1", "clinic", edited, []byte("context: 1\n")).Return(nil, exchange.ErrLayerUtilityFailed).Once()
		}, exchange.ErrLayerUtilityFailed},
		{"save", func(_ *testing.T, m ucMocks) {
			m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
			arrangeLock(m)
			m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(nil, nil).Once()
			m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
			m.changes.EXPECT().Replay(mock.Anything, "p1", "clinic", "Аналитик", 4).Return(replayed, nil).Once()
			m.editor.EXPECT().EditMap(mock.Anything, mock.Anything).Return(&exchange.MapEdit{
				Pull: []exchange.ChangeItem{}, Items: added, Source: edited, Save: func(context.Context) error { return failure },
			}, nil).Once()
			m.changes.EXPECT().Record(mock.Anything, mock.Anything).Return(&exchange.EditMapOutput{N: 5, Version: 5}, nil).Once()
			arrangeCheck(m)
		}, failure},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			tc.arrange(t, m)

			got, err := uc.EditMap(identitytest.Admin("a1"), addPoint)

			require.ErrorIs(t, err, tc.want)
			require.Nil(t, got)
		})
	}
}

// Перенос у папки без отметки загрузки — сбой состояния папки, а не «карты нет»: 409 с выходом — загрузить карту,
// которая поставит отметку, а не 404.
func TestEditMap_PullWithoutLoad(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	saved := 0
	m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	arrangeLock(m)
	m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(nil, nil).Once()
	m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
	m.changes.EXPECT().Replay(mock.Anything, "p1", "clinic", "Аналитик", 4).Return(replayed, nil).Once()
	m.editor.EXPECT().EditMap(mock.Anything, mock.Anything).Return(&exchange.MapEdit{Pull: pulled, Items: added, Save: saveIn(t, &saved)}, nil).Once()

	got, err := uc.EditMap(identitytest.Admin("a1"), addPoint)

	require.ErrorIs(t, err, exchange.ErrFilesDiverged)
	require.ErrorContains(t, err, "map clinic has a pull without a load stamp")
	require.Nil(t, got)
	require.Zero(t, saved)
}

// Отмена своей последней правки: её номер — значение, элементы правки — расчёту отмены; в журнал ложится правка undo
// с версией журнала сейчас: отмену сверяют со всем журналом, столкновением она не ложится, даже с устаревшего вида.
func TestEditMap_Undo(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	saved := 0
	own := &exchange.Replay{Items: replayed.Items, Refs: replayed.Refs, Own: &exchange.OwnChange{N: 5, Items: added}, Version: 5}
	undo := exchange.EditMapInput{
		ProjectID: "p1", Slug: "clinic", Action: "undo", Ref: "xpm:map:clinic", Value: json.RawMessage(`5`), Expected: 4, Seen: &seen,
		RequestID: requestID,
	}
	back := []exchange.ChangeItem{{Ref: "xpm:point:clinic/18", Op: "удаление", Before: json.RawMessage(`{"id":"18"}`)}}
	m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, undoHash).Return(nil, nil).Once()
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	arrangeLock(m)
	m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(nil, nil).Once()
	m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, undoHash).Return(nil, nil).Once()
	m.changes.EXPECT().Replay(mock.Anything, "p1", "clinic", "Аналитик", 4).Return(own, nil).Once()
	m.editor.EXPECT().EditMap(mock.MatchedBy(pgkit.InTx), exchange.MapEditInput{
		ProjectID: "p1", Slug: "clinic", Action: "undo", Ref: "xpm:map:clinic", Value: undo.Value, Undo: added,
		Journal: replayed.Items, Taken: replayed.Refs,
	}).Return(&exchange.MapEdit{Pull: []exchange.ChangeItem{}, Items: back, Source: edited, Save: saveIn(t, &saved)}, nil).Once()
	want := &exchange.EditMapOutput{N: 6, Items: placedOf(back...), Version: 6}
	m.changes.EXPECT().Record(mock.Anything, exchange.RecordInput{
		ProjectID: "p1", Slug: "clinic", Expected: 5, RequestID: requestID, Hash: undoHash, Drafts: []exchange.Draft{
			{At: "2026-01-01T12:00:00Z", By: "Аналитик", Action: "undo", Items: back},
		},
	}).Return(want, nil).Once()
	arrangeCheck(m)
	m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
	arrangePlaced(m, back)

	got, err := uc.EditMap(identitytest.Admin("a1"), undo)

	require.NoError(t, err)
	require.Same(t, want, got)
	require.Equal(t, 1, saved)
}

// Отменяют только свою последнюю правку: своих правок нет или номер не тот — ErrUndoUnavailable; номер не числом —
// ErrInvalidEdit. Расчёта и записи нет.
func TestEditMap_UndoRefused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		own   *exchange.OwnChange
		value string
		want  error
	}{
		{"no own edits", nil, `5`, exchange.ErrUndoUnavailable},
		{"not the last own edit", &exchange.OwnChange{N: 6, Items: added}, `5`, exchange.ErrUndoUnavailable},
		{"not a number", &exchange.OwnChange{N: 5, Items: added}, `"5"`, exchange.ErrInvalidEdit},
		{"no number", &exchange.OwnChange{N: 5, Items: added}, ``, exchange.ErrInvalidEdit},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, mock.Anything).Return(nil, nil).Once()
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
			arrangeLock(m)
			m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(nil, nil).Once()
			m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, mock.Anything).Return(nil, nil).Once()
			m.changes.EXPECT().Replay(mock.Anything, "p1", "clinic", "Аналитик", 5).Return(&exchange.Replay{Own: tc.own, Version: 5}, nil).Once()
			undo := exchange.EditMapInput{
				ProjectID: "p1", Slug: "clinic", Action: "undo", Ref: "xpm:map:clinic", Value: json.RawMessage(tc.value), Expected: 5,
				Seen: &seen, RequestID: requestID,
			}

			got, err := uc.EditMap(identitytest.Admin("a1"), undo)

			require.ErrorIs(t, err, tc.want)
			require.Nil(t, got)
		})
	}
}

// Отказ проверки итога — в логе коды ошибок утилиты, без предупреждений: по ним видно, какое правило не пустило правку.
func TestEditMap_CheckRefusalLogged(t *testing.T) {
	t.Parallel()
	rec := logtest.Capture()
	uc, m := newLoggedUC(t, rec)
	saved := 0
	arrangeEdit(t, m, &saved)
	m.changes.EXPECT().Record(mock.Anything, mock.Anything).Return(&exchange.EditMapOutput{N: 6, Version: 6}, nil).Once()
	m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return([]byte("context: 1\n"), nil).Once()
	m.strategy.EXPECT().CheckEdit(mock.Anything, "p1", "clinic", edited, []byte("context: 1\n")).Return([]exchange.Finding{
		{Code: "XPM-S03", Severity: "error"}, {Code: "XPM-W01", Severity: "warning"}, {Code: "CTX-N01", Severity: "error"},
	}, exchange.ErrEditCheckFailed).Once()

	_, err := uc.EditMap(identitytest.Admin("a1"), addPoint)

	require.ErrorIs(t, err, exchange.ErrEditCheckFailed)
	require.Zero(t, saved)
	entry, ok := rec.Find(slog.LevelWarn, "map edit refused by the layer check")
	require.True(t, ok)
	require.Equal(t, []any{"XPM-S03", "CTX-N01"}, entry.KV["codes"])
	require.Equal(t, []string{"p1", "clinic"}, []string{entry.Str("project_id"), entry.Str("map")})
}

// Правка рвёт ссылки карты: кто ссылается — в логе с адресом карты, ответ — тот же отказ.
func TestEditMap_BrokenReferenceLogged(t *testing.T) {
	t.Parallel()
	rec := logtest.Capture()
	uc, m := newLoggedUC(t, rec)
	m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	arrangeLock(m)
	m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(nil, nil).Once()
	m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
	m.changes.EXPECT().Replay(mock.Anything, "p1", "clinic", "Аналитик", 4).Return(replayed, nil).Once()
	m.editor.EXPECT().EditMap(mock.Anything, mock.Anything).
		Return(nil, fmt.Errorf("%w: point 17: no lane patient", exchange.ErrBrokenReference)).Once()

	_, err := uc.EditMap(identitytest.Admin("a1"), addPoint)

	require.ErrorIs(t, err, exchange.ErrBrokenReference)
	entry, ok := rec.Find(slog.LevelWarn, "map edit refused: broken references")
	require.True(t, ok)
	require.Contains(t, entry.Str("reason"), "point 17: no lane patient")
	require.Equal(t, []string{"p1", "clinic"}, []string{entry.Str("project_id"), entry.Str("map")})
}

// Места элементов ответа — с карты сейчас и из журнала: значение места и действующая правка; не прочесть журнал или
// карту — отказ ответа.
func TestEditMap_Placed(t *testing.T) {
	t.Parallel()
	behind := &exchange.ChangeStamp{N: 6, By: "Аналитик", At: "2026-01-01T12:00:00Z"}
	uc, m := newUC(t)
	done := &exchange.EditMapOutput{N: 6, Items: placedOf(added...), Version: 6, Replayed: true}
	m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(done, nil).Once()
	m.journal.EXPECT().Placed(mock.Anything, "p1", "clinic", added).Return([]exchange.PlacedItem{{ChangeItem: added[0], Behind: behind}}, nil).Once()
	m.mapRead.EXPECT().Values(mock.Anything, "p1", "clinic", added).Return([]json.RawMessage{json.RawMessage(`{"id":"18"}`)}, nil).Once()

	got, err := uc.EditMap(identitytest.Admin("a1"), addPoint)

	require.NoError(t, err)
	require.Equal(t, []exchange.PlacedItem{{ChangeItem: added[0], Current: json.RawMessage(`{"id":"18"}`), Behind: behind}}, got.Items)
	failure := errors.New("db down")
	for _, values := range []bool{false, true} {
		uc, m := newUC(t)
		m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).
			Return(&exchange.EditMapOutput{N: 6, Items: placedOf(added...), Version: 6, Replayed: true}, nil).Once()
		if values {
			m.journal.EXPECT().Placed(mock.Anything, "p1", "clinic", added).Return(placedOf(added...), nil).Once()
			m.mapRead.EXPECT().Values(mock.Anything, "p1", "clinic", added).Return(nil, failure).Once()
		} else {
			m.journal.EXPECT().Placed(mock.Anything, "p1", "clinic", added).Return(nil, failure).Once()
		}

		got, err := uc.EditMap(identitytest.Admin("a1"), addPoint)

		require.ErrorIs(t, err, failure)
		require.Nil(t, got)
	}
}

// stale — журнал на версии 6, а автор видел 4: вид автора собирается из view.
var stale = &exchange.Replay{Items: replayed.Items, Refs: replayed.Refs, Version: 6, View: []exchange.ChangeItem{{Ref: "xpm:map:clinic", Op: "добавление"}}}

// arrangeStale — правка addPoint с устаревшего вида до проверки столкновения: подпись, замок папки с отметкой загрузки
// loaded, журнал с видом автора и расчёт правки на нём с переносом; ответ — вход расчёта.
func arrangeStale(m ucMocks, loaded *exchange.Stamp) exchange.MapEditInput {
	m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	arrangeLock(m)
	m.folders.EXPECT().BeginWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(loaded, nil).Once()
	m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
	m.changes.EXPECT().Replay(mock.MatchedBy(pgkit.InTx), "p1", "clinic", "Аналитик", 4).Return(stale, nil).Once()
	input := exchange.MapEditInput{
		ProjectID: "p1", Slug: "clinic", Action: "add", Ref: "xpm:point:clinic", Value: addPoint.Value,
		Journal: stale.Items, Taken: stale.Refs, View: stale.View,
	}
	m.editor.EXPECT().PlanView(mock.MatchedBy(pgkit.InTx), input).Return(&exchange.MapEdit{Pull: pulled, Items: added}, nil).Once()
	return input
}

// arrangeConfirm — проверка пришедшего на карте сейчас: подтверждение элементов правки addPoint, итог err.
func arrangeConfirm(m ucMocks, err error) {
	m.editor.EXPECT().EditMap(mock.MatchedBy(pgkit.InTx), exchange.MapEditInput{
		ProjectID: "p1", Slug: "clinic", Action: "confirm", Ref: "xpm:map:clinic", Journal: stale.Items, Taken: stale.Refs,
		Incoming: added,
	}).Return(&exchange.MapEdit{Items: added}, err).Once()
}

// collisionRecord — запись правки addPoint столкновением с ожидаемой версией автора: перенос с отметкой загрузки, за ним
// правка, посчитанная на его виде.
var collisionRecord = exchange.RecordInput{
	ProjectID: "p1", Slug: "clinic", Expected: 4, RequestID: requestID, Hash: addHash, Drafts: []exchange.Draft{
		{At: "2025-12-31T05:30:00Z", By: "агент", Action: "pull", Items: pulled},
		{At: "2026-01-01T12:00:00Z", By: "Аналитик", Action: "add", Items: added},
	},
}

// Правка с устаревшего вида, чьи места после него меняли, ложится столкновением: расчёт — на карте, какой её видел
// автор, перенос — перед ней, карта не правится и утилитой не проверяется, файлы догоняют журнал; ответ — элементы с
// местами на карте сейчас. Отказ подтверждения не того вида, что пришедшее уже на карте, столкновению не мешает.
func TestEditMap_Collision(t *testing.T) {
	t.Parallel()
	for _, confirm := range []error{nil, exchange.ErrElementNotFound} {
		uc, m := newUC(t)
		arrangeStale(m, &exchange.Stamp{By: "агент", At: loadedAt})
		m.changes.EXPECT().Collides(mock.MatchedBy(pgkit.InTx), "p1", "clinic", 4, added).Return(true, nil).Once()
		arrangeConfirm(m, confirm)
		m.changes.EXPECT().Record(mock.MatchedBy(pgkit.InTx), collisionRecord).Return(&exchange.EditMapOutput{
			N: 8, By: "Аналитик", At: "2026-01-01T12:00:00Z", State: "столкновение", Items: placedOf(added...), Version: 8,
		}, nil).Once()
		m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
		behind := &exchange.ChangeStamp{N: 7, By: "Врач", At: "2026-01-01T11:00:00Z"}
		m.journal.EXPECT().Placed(mock.Anything, "p1", "clinic", added).Return([]exchange.PlacedItem{{ChangeItem: added[0], Behind: behind}}, nil).Once()
		m.mapRead.EXPECT().Values(mock.Anything, "p1", "clinic", added).Return([]json.RawMessage{json.RawMessage(`{"id":"18","name":"Звонок"}`)}, nil).Once()

		got, err := uc.EditMap(identitytest.Admin("a1"), addPoint)

		require.NoError(t, err, "%v", confirm)
		require.Equal(t, &exchange.EditMapOutput{
			N: 8, By: "Аналитик", At: "2026-01-01T12:00:00Z", State: "столкновение", Version: 8,
			Items: []exchange.PlacedItem{{ChangeItem: added[0], Current: json.RawMessage(`{"id":"18","name":"Звонок"}`), Behind: behind}},
		}, got, "%v", confirm)
	}
}

// Места не пересеклись — обычная правка: расчёт на карте сейчас с видом автора во входе, запись с его версией,
// проверка утилитой и карта в базу.
func TestEditMap_NoCollision(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	saved := 0
	input := arrangeStale(m, &exchange.Stamp{By: "агент", At: loadedAt})
	m.changes.EXPECT().Collides(mock.MatchedBy(pgkit.InTx), "p1", "clinic", 4, added).Return(false, nil).Once()
	m.editor.EXPECT().EditMap(mock.MatchedBy(pgkit.InTx), input).
		Return(&exchange.MapEdit{Pull: pulled, Items: added, Source: edited, Save: saveIn(t, &saved)}, nil).Once()
	want := &exchange.EditMapOutput{N: 8, Items: placedOf(added...), Version: 8}
	m.changes.EXPECT().Record(mock.MatchedBy(pgkit.InTx), collisionRecord).Return(want, nil).Once()
	arrangeCheck(m)
	m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
	arrangePlaced(m, added)

	got, err := uc.EditMap(identitytest.Admin("a1"), addPoint)

	require.NoError(t, err)
	require.Same(t, want, got)
	require.Equal(t, 1, saved)
}

// Запись столкновения отдала повтор ключа запроса — ответ записанный как есть, и не столкновением; файлы не пишутся.
func TestEditMap_CollisionReplayed(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	arrangeStale(m, &exchange.Stamp{By: "агент", At: loadedAt})
	m.changes.EXPECT().Collides(mock.MatchedBy(pgkit.InTx), "p1", "clinic", 4, added).Return(true, nil).Once()
	arrangeConfirm(m, nil)
	want := &exchange.EditMapOutput{N: 8, Items: placedOf(added...), Version: 8, Replayed: true}
	m.changes.EXPECT().Record(mock.MatchedBy(pgkit.InTx), collisionRecord).Return(want, nil).Once()
	arrangePlaced(m, added)

	got, err := uc.EditMap(identitytest.Admin("a1"), addPoint)

	require.NoError(t, err)
	require.Same(t, want, got)
}

// Отказы правки с устаревшего вида: пришедшее уже на карте — правка ничего не меняет, устойчивую карту не правят и
// столкновением; сбой расчёта на виде автора, сверки и записи — как есть; перенос без отметки загрузки и запись не
// столкновением — сбой состояния.
func TestEditMap_CollisionRefused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	stamp := &exchange.Stamp{By: "агент", At: loadedAt}
	tests := []struct {
		name    string
		loaded  *exchange.Stamp
		arrange func(m ucMocks)
		want    error
	}{
		{"the incoming is on the map", stamp, func(m ucMocks) {
			m.changes.EXPECT().Collides(mock.Anything, "p1", "clinic", 4, added).Return(true, nil).Once()
			arrangeConfirm(m, exchange.ErrNothingChanged)
		}, exchange.ErrNothingChanged},
		{"the map is stable", stamp, func(m ucMocks) {
			m.changes.EXPECT().Collides(mock.Anything, "p1", "clinic", 4, added).Return(true, nil).Once()
			arrangeConfirm(m, exchange.ErrMapStable)
		}, exchange.ErrMapStable},
		{"no overlap check", stamp, func(m ucMocks) {
			m.changes.EXPECT().Collides(mock.Anything, "p1", "clinic", 4, added).Return(false, failure).Once()
		}, failure},
		{"a pull without a load stamp", nil, func(m ucMocks) {
			m.changes.EXPECT().Collides(mock.Anything, "p1", "clinic", 4, added).Return(true, nil).Once()
			arrangeConfirm(m, nil)
		}, exchange.ErrFilesDiverged},
		{"the record fails", stamp, func(m ucMocks) {
			m.changes.EXPECT().Collides(mock.Anything, "p1", "clinic", 4, added).Return(true, nil).Once()
			arrangeConfirm(m, nil)
			m.changes.EXPECT().Record(mock.Anything, collisionRecord).Return(nil, failure).Once()
		}, failure},
		{"recorded without a collision", stamp, func(m ucMocks) {
			m.changes.EXPECT().Collides(mock.Anything, "p1", "clinic", 4, added).Return(true, nil).Once()
			arrangeConfirm(m, nil)
			m.changes.EXPECT().Record(mock.Anything, collisionRecord).Return(&exchange.EditMapOutput{N: 8, Version: 8}, nil).Once()
		}, exchange.ErrFilesDiverged},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			arrangeStale(m, tc.loaded)
			tc.arrange(m)

			got, err := uc.EditMap(identitytest.Admin("a1"), addPoint)

			require.ErrorIs(t, err, tc.want)
			require.Nil(t, got)
		})
	}
	uc, m := newUC(t)
	m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	arrangeLock(m)
	m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(stamp, nil).Once()
	m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, addHash).Return(nil, nil).Once()
	m.changes.EXPECT().Replay(mock.Anything, "p1", "clinic", "Аналитик", 4).Return(stale, nil).Once()
	m.editor.EXPECT().PlanView(mock.Anything, mock.Anything).Return(nil, exchange.ErrElementNotFound).Once()

	got, err := uc.EditMap(identitytest.Admin("a1"), addPoint)

	require.ErrorIs(t, err, exchange.ErrElementNotFound, "the edit is refused on the view of the author")
	require.Nil(t, got)
}

// Неразобранные правки карты — с местами на карте сейчас: значения всех правок — одним чтением карты по порядку
// элементов; не прочесть карту — отказ.
func TestGetMap_PendingPlaces(t *testing.T) {
	t.Parallel()
	one := exchange.ChangeItem{Ref: "xpm:point:clinic/1", Field: "name", Op: "изменение", Before: json.RawMessage(`"а"`), After: json.RawMessage(`"б"`)}
	two := exchange.ChangeItem{Ref: "xpm:point:clinic/2", Op: "удаление", Before: json.RawMessage(`{"id":"2"}`)}
	three := exchange.ChangeItem{Ref: "xpm:lane:clinic/lab", Op: "перестановка", Before: json.RawMessage(`"doctor"`), After: json.RawMessage(`null`)}
	journal := func() *exchange.Journal {
		return &exchange.Journal{Version: 6, Pending: []exchange.Change{
			{N: 5, State: "столкновение", Items: placedOf(one)},
			{N: 6, State: "допущение", Items: placedOf(two, three)},
		}}
	}
	read := func(m ucMocks) {
		m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
		m.builtin.EXPECT().Default(mock.Anything).Return(nil, nil).Once()
		m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(journal(), nil).Once()
		m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(clinicMap, nil).Once()
	}
	uc, m := newUC(t)
	read(m)
	m.mapRead.EXPECT().Values(mock.Anything, "p1", "clinic", []exchange.ChangeItem{one, two, three}).
		Return([]json.RawMessage{json.RawMessage(`"в"`), nil, json.RawMessage(`"admin"`)}, nil).Once()
	m.threads.EXPECT().Head(mock.Anything, "p1", "clinic").Return(exchange.CommentsHead{}, nil).Once()

	view, err := uc.GetMap(identitytest.Admin("a1"), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, []exchange.PlacedItem{{ChangeItem: one, Current: json.RawMessage(`"в"`)}}, view.Pending[0].Items)
	require.Equal(t, []exchange.PlacedItem{{ChangeItem: two}, {ChangeItem: three, Current: json.RawMessage(`"admin"`)}}, view.Pending[1].Items)
	failure := errors.New("db down")
	uc, m = newUC(t)
	read(m)
	m.mapRead.EXPECT().Values(mock.Anything, "p1", "clinic", []exchange.ChangeItem{one, two, three}).Return(nil, failure).Once()

	view, err = uc.GetMap(identitytest.Admin("a1"), "p1", "clinic")

	require.ErrorIs(t, err, failure)
	require.Nil(t, view)
}
