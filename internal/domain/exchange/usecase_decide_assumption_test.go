package exchange_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

const (
	// assumedConfirmHash и assumedRejectHash — отпечатки тел разбора допущения 3.
	assumedConfirmHash = "4d7a92d3a09e6f48a1869295b2b684c16fe68137e193e58d0a7f79222a900172"
	assumedRejectHash  = "4d9ef91cbd01f62723d3697f89ecb1c03c06e2c772882a8adf05bcfa116617b0"
)

var (
	// Элементы допущения агента: изменение и удаление поля уже на карте, удаление элемента — нет, пока его не
	// подтвердят.
	assumedRename    = exchange.ChangeItem{Ref: "xpm:point:clinic/2", Field: "name", Op: "изменение", Before: json.RawMessage(`"а"`), After: json.RawMessage(`"б"`)}
	assumedNoteGone  = exchange.ChangeItem{Ref: "xpm:point:clinic/2", Field: "note", Op: "удаление", Before: json.RawMessage(`"в"`)}
	assumedRemoval   = exchange.ChangeItem{Ref: "xpm:point:clinic/7", Op: "удаление", Before: json.RawMessage(`{"id":"7"}`)}
	assumedItems     = []exchange.ChangeItem{added[0], assumedRename, assumedNoteGone, assumedRemoval}
	decideAssumption = exchange.DecideMapInput{ProjectID: "p1", Slug: "clinic", N: 3, Decision: "confirm", Seen: &seen, RequestID: requestID}
)

// arrangeDecideAssumed — разбор допущения 3 с элементами items до решения: подпись, замок папки, повтора ключа нет.
func arrangeDecideAssumed(m ucMocks, hash string, items []exchange.ChangeItem) {
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	arrangeLock(m)
	m.folders.EXPECT().BeginWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).
		Return(nil, nil).Once()
	m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, hash).Return(nil, nil).Once()
	m.journal.EXPECT().Journal(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(&exchange.Journal{Version: 7, Pending: []exchange.Change{
		{N: 3, State: "допущение", Items: placedOf(items...)},
	}}, nil).Once()
}

// arrangeAssumedEdit — разбор допущения считается на карте сейчас по журналу версии 7: input — действие и элементы
// расчёта; итог — edit и err.
func arrangeAssumedEdit(m ucMocks, input exchange.MapEditInput, edit *exchange.MapEdit, err error) {
	m.changes.EXPECT().Replay(mock.MatchedBy(pgkit.InTx), "p1", "clinic", "Аналитик", 7).Return(replayed, nil).Once()
	input.ProjectID, input.Slug, input.Ref, input.Journal, input.Taken = "p1", "clinic", "xpm:map:clinic", replayed.Items, replayed.Refs
	m.editor.EXPECT().EditMap(mock.MatchedBy(pgkit.InTx), input).Return(edit, err).Once()
}

// arrangeDecided — разбор допущения 3 записан правкой с элементами items; итог проверен утилитой, если карта
// менялась, файлы догоняют базу, ответ — с местами элементов.
func arrangeDecided(m ucMocks, hash, decision string, items []exchange.ChangeItem, checked bool) *exchange.EditMapOutput {
	out := &exchange.EditMapOutput{N: 8, By: "Аналитик", At: "2026-01-01T12:00:00Z", Items: placedOf(items...), Version: 8}
	m.changes.EXPECT().Decide(mock.MatchedBy(pgkit.InTx), exchange.DecideInput{
		ProjectID: "p1", Slug: "clinic", N: 3, RequestID: requestID, Hash: hash, Drafts: []exchange.Draft{
			{At: "2026-01-01T12:00:00Z", By: "Аналитик", Action: decision, Items: items},
		},
	}).Return(out, nil).Once()
	if checked {
		arrangeCheck(m)
	}
	m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(false, nil).Once()
	arrangePlaced(m, items)
	return out
}

// Подтверждение допущения с удалением элемента: на карту встаёт только удаление — расчёт по нему, итог проверен утилитой
// и записан; элементы разбора — элементы допущения как есть, след.
func TestDecideMapChange_ConfirmAssumption(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	saved := 0
	arrangeDecideAssumed(m, assumedConfirmHash, assumedItems)
	removed := []exchange.ChangeItem{{Ref: assumedRemoval.Ref, Op: "удаление", Before: json.RawMessage(`{"id":"7","name":"Звонок"}`)}}
	arrangeAssumedEdit(m, exchange.MapEditInput{Action: "confirm", Incoming: []exchange.ChangeItem{assumedRemoval}},
		&exchange.MapEdit{Items: removed, Source: edited, Save: saveIn(t, &saved)}, nil)
	out := arrangeDecided(m, assumedConfirmHash, "confirm", assumedItems, true)

	got, err := uc.DecideMapChange(identitytest.Admin("a1"), decideAssumption)

	require.NoError(t, err)
	require.Equal(t, &exchange.DecideMapOutput{Change: *out, Decided: 3, State: "подтверждено"}, got)
	require.Equal(t, 1, saved)
}

// Отклонение допущения возвращает его элементы к before, как отмена правки: удаление элемента не действовало — его в
// расчёте нет; элементы разбора — обратные, итог проверен утилитой и записан.
func TestDecideMapChange_RejectAssumption(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	saved := 0
	arrangeDecideAssumed(m, assumedRejectHash, assumedItems)
	inverse := []exchange.ChangeItem{
		{Ref: assumedNoteGone.Ref, Field: "note", Op: "добавление", After: assumedNoteGone.Before},
		{Ref: assumedRename.Ref, Field: "name", Op: "изменение", Before: assumedRename.After, After: assumedRename.Before},
		{Ref: added[0].Ref, Op: "удаление", Before: added[0].After},
	}
	arrangeAssumedEdit(m, exchange.MapEditInput{Action: "undo", Undo: []exchange.ChangeItem{added[0], assumedRename, assumedNoteGone}},
		&exchange.MapEdit{Items: inverse, Source: edited, Save: saveIn(t, &saved)}, nil)
	out := arrangeDecided(m, assumedRejectHash, "reject", inverse, true)
	in := decideAssumption
	in.Decision = "reject"

	got, err := uc.DecideMapChange(identitytest.Admin("a1"), in)

	require.NoError(t, err)
	require.Equal(t, &exchange.DecideMapOutput{Change: *out, Decided: 3, State: "отклонено"}, got)
	require.Equal(t, 1, saved)
}

// Разбор допущения, который карту не меняет, — след: подтверждение без удалений элементов, отклонение из одних удалений
// и подтверждение удаления, которого на карте уже нет. Элементы разбора — элементы допущения как есть, без проверки
// утилитой и записи карты.
func TestDecideMapChange_AssumptionStays(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		decision string
		hash     string
		items    []exchange.ChangeItem
		gone     bool
	}{
		{"confirm without removals", "confirm", assumedConfirmHash, []exchange.ChangeItem{added[0], assumedRename, assumedNoteGone}, false},
		{"reject of removals only", "reject", assumedRejectHash, []exchange.ChangeItem{assumedRemoval}, false},
		{"confirm of a removal already done", "confirm", assumedConfirmHash, []exchange.ChangeItem{assumedRemoval}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			arrangeDecideAssumed(m, tc.hash, tc.items)
			if tc.gone {
				arrangeAssumedEdit(m, exchange.MapEditInput{Action: "confirm", Incoming: tc.items}, nil, exchange.ErrNothingChanged)
			}
			out := arrangeDecided(m, tc.hash, tc.decision, tc.items, false)
			in := decideAssumption
			in.Decision = tc.decision

			got, err := uc.DecideMapChange(identitytest.Admin("a1"), in)

			require.NoError(t, err)
			require.Equal(t, out, &got.Change)
		})
	}
}

// Элементы допущения изменили после него — перенос из файлов: отклонение затёрло бы позднее, отказ ErrElementChanged
// без записи разбора.
func TestDecideMapChange_RejectAssumptionChanged(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	arrangeDecideAssumed(m, assumedRejectHash, []exchange.ChangeItem{assumedRename})
	arrangeAssumedEdit(m, exchange.MapEditInput{Action: "undo", Undo: []exchange.ChangeItem{assumedRename}}, nil, exchange.ErrElementChanged)
	in := decideAssumption
	in.Decision = "reject"

	got, err := uc.DecideMapChange(identitytest.Admin("a1"), in)

	require.ErrorIs(t, err, exchange.ErrElementChanged)
	require.Nil(t, got)
}

// Подтверждение допущения со связями-допущениями: их формулировки встают подтверждёнными подписью и временем разбора —
// расчёт по ним, итог проверен утилитой и записан; подтверждённая раньше формулировка и числа — как есть, элементы
// разбора — элементы допущения как есть.
func TestDecideMapChange_ConfirmAssumptionClaims(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	saved := 0
	claim := func(state, by string) string {
		return `{"state":"` + state + `","by":"` + by + `","at":"2026-01-01T09:00:00Z","origin":"агент"}`
	}
	linked := exchange.ChangeItem{Ref: "xpm:point:clinic/3", Op: "добавление", After: json.RawMessage(`{"id":"3","refs":[` +
		`{"ref":"xpm:point:clinic/4","claim":` + claim("допущение", "агент") + `},` +
		`{"ref":"xpm:point:clinic/5","claim":` + claim("подтверждено", "Врач") + `}],"weight":1.50}`)}
	items := []exchange.ChangeItem{linked, assumedRename}
	arrangeDecideAssumed(m, assumedConfirmHash, items)
	claimed := exchange.ChangeItem{Ref: linked.Ref, Op: "изменение", Before: linked.After, After: json.RawMessage(`{"id":"3","refs":[` +
		`{"claim":{"at":"2026-01-01T12:00:00Z","by":"Аналитик","origin":"агент","state":"подтверждено"},"ref":"xpm:point:clinic/4"},` +
		`{"claim":{"at":"2026-01-01T09:00:00Z","by":"Врач","origin":"агент","state":"подтверждено"},"ref":"xpm:point:clinic/5"}],"weight":1.50}`)}
	arrangeAssumedEdit(m, exchange.MapEditInput{Action: "confirm", Incoming: []exchange.ChangeItem{claimed}},
		&exchange.MapEdit{Items: []exchange.ChangeItem{claimed}, Source: edited, Save: saveIn(t, &saved)}, nil)
	out := arrangeDecided(m, assumedConfirmHash, "confirm", items, true)

	got, err := uc.DecideMapChange(identitytest.Admin("a1"), decideAssumption)

	require.NoError(t, err)
	require.Equal(t, &exchange.DecideMapOutput{Change: *out, Decided: 3, State: "подтверждено"}, got)
	require.Equal(t, 1, saved)
}
