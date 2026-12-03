package exchange_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

var (
	// restored — действующие правки после отмены своего разбора: карта встаёт на собранную из них.
	restored = []exchange.ChangeItem{{Ref: "xpm:map:clinic", Op: "добавление"}, {Ref: "xpm:point:clinic/9", Op: "добавление"}}
	// ownDecision — своя последняя правка — confirm 5 с элементами added.
	ownDecision  = &exchange.OwnChange{N: 5, Action: "confirm", Items: added, Restore: restored}
	undoDecision = exchange.EditMapInput{
		ProjectID: "p1", Slug: "clinic", Action: "undo", Ref: "xpm:map:clinic", Value: json.RawMessage(`5`), Expected: 4, Seen: &seen,
		RequestID: requestID,
	}
)

// arrangeUndoDecision — отмена своего разбора до расчёта: подпись, замок папки с отметкой загрузки loaded, журнал со
// своим разбором own и сверка его элементов с правками после него: changed — их меняли, fails — сбой сверки.
func arrangeUndoDecision(m ucMocks, own *exchange.OwnChange, loaded *exchange.Stamp, changed bool, fails error) {
	m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, undoHash).Return(nil, nil).Once()
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	arrangeLock(m)
	m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).
		Return(loaded, nil).Once()
	m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, undoHash).Return(nil, nil).Once()
	m.changes.EXPECT().Replay(mock.Anything, "p1", "clinic", "Аналитик", 4).
		Return(&exchange.Replay{Items: replayed.Items, Refs: replayed.Refs, Own: own, Version: 5}, nil).Once()
	m.changes.EXPECT().Collides(mock.MatchedBy(pgkit.InTx), "p1", "clinic", 5, added).Return(changed, fails).Once()
}

// decisionUndoInput — расчёт отмены разбора: карта встаёт по действующим правкам без него, обратных элементов нет.
var decisionUndoInput = exchange.MapEditInput{
	ProjectID: "p1", Slug: "clinic", Action: "undo", Ref: "xpm:map:clinic", Value: json.RawMessage(`5`), Restore: restored,
	Journal: replayed.Items, Taken: replayed.Refs,
}

// Отмена своего разбора ставит карту по действующим правкам без него: перенос из файлов — перед отменой, отмена — правкой
// undo с элементами расчёта, итог проверен утилитой и записан, файлы догоняют базу.
func TestEditMap_UndoDecision(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	saved := 0
	back := []exchange.ChangeItem{{Ref: "xpm:point:clinic/18", Op: "удаление", Before: json.RawMessage(`{"id":"18"}`)}}
	pull := []exchange.ChangeItem{{Ref: "xpm:point:clinic/7", Op: "добавление", After: json.RawMessage(`{"id":"7"}`)}}
	arrangeUndoDecision(m, ownDecision, &exchange.Stamp{At: loadedAt, By: "агент"}, false, nil)
	m.editor.EXPECT().EditMap(mock.MatchedBy(pgkit.InTx), decisionUndoInput).
		Return(&exchange.MapEdit{Pull: pull, Items: back, Source: edited, Save: saveIn(t, &saved)}, nil).Once()
	want := &exchange.EditMapOutput{N: 7, Items: placedOf(back...), Version: 7}
	m.changes.EXPECT().Record(mock.MatchedBy(pgkit.InTx), exchange.RecordInput{
		ProjectID: "p1", Slug: "clinic", Expected: 5, RequestID: requestID, Hash: undoHash, Drafts: []exchange.Draft{
			{At: "2025-12-31T05:30:00Z", By: "агент", Action: "pull", Items: pull},
			{At: "2026-01-01T12:00:00Z", By: "Аналитик", Action: "undo", Items: back},
		},
	}).Return(want, nil).Once()
	arrangeCheck(m)
	m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
	arrangePlaced(m, back)

	got, err := uc.EditMap(identitytest.Admin("a1"), undoDecision)

	require.NoError(t, err)
	require.Same(t, want, got)
	require.Equal(t, 1, saved)
}

// Разбор карту не менял — отмена тоже след: элементы разбора как есть, без переноса, проверки и записи карты; файлы
// догоняют журнал.
func TestEditMap_UndoDecisionTrace(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	arrangeUndoDecision(m, ownDecision, nil, false, nil)
	m.editor.EXPECT().EditMap(mock.MatchedBy(pgkit.InTx), decisionUndoInput).Return(nil, exchange.ErrNothingChanged).Once()
	want := &exchange.EditMapOutput{N: 6, Items: placedOf(added...), Version: 6}
	m.changes.EXPECT().Record(mock.MatchedBy(pgkit.InTx), exchange.RecordInput{
		ProjectID: "p1", Slug: "clinic", Expected: 5, RequestID: requestID, Hash: undoHash, Drafts: []exchange.Draft{
			{At: "2026-01-01T12:00:00Z", By: "Аналитик", Action: "undo", Items: added},
		},
	}).Return(want, nil).Once()
	m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
	arrangePlaced(m, added)

	got, err := uc.EditMap(identitytest.Admin("a1"), undoDecision)

	require.NoError(t, err)
	require.Same(t, want, got)
}

// Элементы разбора меняли после него — ErrElementChanged: отмена затёрла бы позднее изменение; сбой сверки — он сам.
// Отказ расчёта — как есть, и «менять нечего» у отмены правки — тоже: следом бывает только отмена разбора.
func TestEditMap_UndoDecisionRefused(t *testing.T) {
	t.Parallel()
	infra := errors.New("db down")
	tests := []struct {
		name    string
		arrange func(m ucMocks)
		want    error
	}{
		{"changed after the decision", func(m ucMocks) { arrangeUndoDecision(m, ownDecision, nil, true, nil) }, exchange.ErrElementChanged},
		{"a reject is a decision too", func(m ucMocks) {
			arrangeUndoDecision(m, &exchange.OwnChange{N: 5, Action: "reject", Items: added, Restore: restored}, nil, true, nil)
		}, exchange.ErrElementChanged},
		{"the check fails", func(m ucMocks) { arrangeUndoDecision(m, ownDecision, nil, false, infra) }, infra},
		{"the map is stable", func(m ucMocks) {
			arrangeUndoDecision(m, ownDecision, nil, false, nil)
			m.editor.EXPECT().EditMap(mock.Anything, decisionUndoInput).Return(nil, exchange.ErrMapStable).Once()
		}, exchange.ErrMapStable},
		{"nothing to undo in an edit", func(m ucMocks) {
			m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, undoHash).Return(nil, nil).Once()
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
			arrangeLock(m)
			m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, mock.Anything).Return(nil, nil).Once()
			m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, undoHash).Return(nil, nil).Once()
			m.changes.EXPECT().Replay(mock.Anything, "p1", "clinic", "Аналитик", 4).
				Return(&exchange.Replay{Own: &exchange.OwnChange{N: 5, Action: "edit", Items: added, Restore: []exchange.ChangeItem{}}, Version: 5}, nil).Once()
			m.editor.EXPECT().EditMap(mock.Anything, mock.MatchedBy(func(in exchange.MapEditInput) bool {
				return len(in.Restore) == 0 && len(in.Undo) == 1
			})).Return(nil, exchange.ErrNothingChanged).Once()
		}, exchange.ErrNothingChanged},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			tc.arrange(m)

			got, err := uc.EditMap(identitytest.Admin("a1"), undoDecision)

			require.ErrorIs(t, err, tc.want)
			require.Nil(t, got)
		})
	}
}
