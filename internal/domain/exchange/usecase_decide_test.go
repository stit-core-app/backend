package exchange_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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

const (
	// confirmHash и rejectHash — отпечатки тел разбора столкновения 5: sha256 номера и решения в кавычках Go.
	confirmHash = "d5b7f1053d73973c89d749e3628151be02f172c68e6f1710c820d7dc2c45f69c"
	rejectHash  = "2923240278481593c854fc31876f61ee1e3b0c55ad10935395bbd4d7fe7bdfaf"
)

var (
	decideConfirm = exchange.DecideMapInput{ProjectID: "p1", Slug: "clinic", N: 5, Decision: "confirm", Seen: &seen, RequestID: requestID}
	// incoming — пришедшее в столкновении 5: что видел автор и что он поставил.
	incoming  = []exchange.ChangeItem{{Ref: "xpm:point:clinic/1", Field: "name", Op: "изменение", Before: json.RawMessage(`"а"`), After: json.RawMessage(`"б"`)}}
	collision = &exchange.Journal{Version: 7, Pending: []exchange.Change{
		{N: 3, State: "допущение", Items: placedOf(added...)},
		{N: 5, State: "столкновение", Items: []exchange.PlacedItem{{ChangeItem: incoming[0], Behind: &exchange.ChangeStamp{N: 6, By: "Врач"}}}},
	}}
	// confirmed — правка подтверждения: до — что на карте сейчас, после — пришедшее.
	confirmed = []exchange.ChangeItem{{Ref: "xpm:point:clinic/1", Field: "name", Op: "изменение", Before: json.RawMessage(`"в"`), After: json.RawMessage(`"б"`)}}
)

// arrangeDecide — разбор до решения: подпись, замок папки с отметкой загрузки loaded, повтора ключа нет, журнал со
// столкновением 5.
func arrangeDecide(m ucMocks, hash string, loaded *exchange.Stamp) {
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	arrangeLock(m)
	m.folders.EXPECT().BeginWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(loaded, nil).Once()
	m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, hash).Return(nil, nil).Once()
	m.journal.EXPECT().Journal(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(collision, nil).Once()
}

// arrangeConfirmCollision — подтверждение считает пришедшее на карте сейчас по журналу версии 7; итог — edit и err.
func arrangeConfirmCollision(m ucMocks, edit *exchange.MapEdit, err error) {
	m.changes.EXPECT().Replay(mock.MatchedBy(pgkit.InTx), "p1", "clinic", "Аналитик", 7).Return(replayed, nil).Once()
	m.editor.EXPECT().EditMap(mock.MatchedBy(pgkit.InTx), exchange.MapEditInput{
		ProjectID: "p1", Slug: "clinic", Action: "confirm", Ref: "xpm:map:clinic", Journal: replayed.Items, Taken: replayed.Refs,
		Incoming: incoming,
	}).Return(edit, err).Once()
}

// Подтверждение: пришедшее встаёт на место действующего — правка confirm с подписью за переносом из файлов, разбор
// столкновения той же записью, итог проверен утилитой слоя, карта — в базу в той же транзакции; файлы догоняют базу;
// ответ — правка разбора с местами на карте, номер и статус столкновения.
func TestDecideMapChange_Confirm(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	saved := 0
	arrangeDecide(m, confirmHash, &exchange.Stamp{By: "агент", At: loadedAt})
	arrangeConfirmCollision(m, &exchange.MapEdit{Pull: pulled, Items: confirmed, Source: edited, Save: saveIn(t, &saved)}, nil)
	out := &exchange.EditMapOutput{N: 9, By: "Аналитик", At: "2026-01-01T12:00:00Z", Items: placedOf(confirmed...), Version: 9}
	m.changes.EXPECT().Decide(mock.MatchedBy(pgkit.InTx), exchange.DecideInput{
		ProjectID: "p1", Slug: "clinic", N: 5, RequestID: requestID, Hash: confirmHash, Drafts: []exchange.Draft{
			{At: "2025-12-31T05:30:00Z", By: "агент", Action: "pull", Items: pulled},
			{At: "2026-01-01T12:00:00Z", By: "Аналитик", Action: "confirm", Items: confirmed},
		},
	}).Return(out, nil).Once()
	arrangeCheck(m)
	m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(false, nil).Once()
	arrangePlaced(m, confirmed)

	got, err := uc.DecideMapChange(identitytest.Admin("a1"), decideConfirm)

	require.NoError(t, err)
	require.Equal(t, &exchange.DecideMapOutput{Change: *out, Decided: 5, State: "подтверждено"}, got)
	require.Equal(t, 1, saved)
}

// Отклонение и подтверждение, чьё пришедшее уже на карте, карту не меняют: в журнал ложится разбор с элементами
// столкновения как есть, без расчёта, проверки утилитой и записи карты.
func TestDecideMapChange_MapStays(t *testing.T) {
	t.Parallel()
	for _, decision := range []string{"reject", "confirm"} {
		uc, m := newUC(t)
		hash := rejectHash
		if decision == "confirm" {
			hash = confirmHash
			arrangeDecide(m, hash, nil)
			arrangeConfirmCollision(m, nil, exchange.ErrNothingChanged)
		} else {
			arrangeDecide(m, hash, nil)
		}
		out := &exchange.EditMapOutput{N: 8, Items: placedOf(incoming...), Version: 8}
		m.changes.EXPECT().Decide(mock.MatchedBy(pgkit.InTx), exchange.DecideInput{
			ProjectID: "p1", Slug: "clinic", N: 5, RequestID: requestID, Hash: hash, Drafts: []exchange.Draft{
				{At: "2026-01-01T12:00:00Z", By: "Аналитик", Action: decision, Items: incoming},
			},
		}).Return(out, nil).Once()
		m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(false, nil).Once()
		arrangePlaced(m, incoming)
		in := decideConfirm
		in.Decision = decision

		got, err := uc.DecideMapChange(identitytest.Admin("a1"), in)

		require.NoError(t, err, decision)
		state := map[string]string{"reject": "отклонено", "confirm": "подтверждено"}[decision]
		require.Equal(t, &exchange.DecideMapOutput{Change: *out, Decided: 5, State: state}, got, decision)
	}
}

// Правка n — не неразобранное столкновение: разбор без элементов, без расчёта; почему разбирать нечего, решает журнал.
func TestDecideMapChange_NotACollision(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	hash := "4d7a92d3a09e6f48a1869295b2b684c16fe68137e193e58d0a7f79222a900172"
	arrangeDecide(m, hash, nil)
	m.changes.EXPECT().Decide(mock.MatchedBy(pgkit.InTx), exchange.DecideInput{
		ProjectID: "p1", Slug: "clinic", N: 3, RequestID: requestID, Hash: hash,
		Drafts: []exchange.Draft{{At: "2026-01-01T12:00:00Z", By: "Аналитик", Action: "confirm", Items: []exchange.ChangeItem{}}},
	}).Return(nil, exchange.ErrChangeNotPending).Once()
	in := decideConfirm
	in.N = 3

	got, err := uc.DecideMapChange(identitytest.Admin("a1"), in)

	require.ErrorIs(t, err, exchange.ErrChangeNotPending)
	require.Nil(t, got)
}

// Повтор ключа, записанный раньше, отдаёт тот разбор без записи и записи файлов.
func TestDecideMapChange_Replayed(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	done := &exchange.EditMapOutput{N: 8, Items: placedOf(confirmed...), Version: 8, Replayed: true}
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	arrangeLock(m)
	m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(nil, nil).Once()
	m.changes.EXPECT().Recorded(mock.MatchedBy(pgkit.InTx), "p1", "clinic", requestID, confirmHash).Return(done, nil).Once()
	arrangePlaced(m, confirmed)

	got, err := uc.DecideMapChange(identitytest.Admin("a1"), decideConfirm)

	require.NoError(t, err)
	require.Equal(t, &exchange.DecideMapOutput{Change: *done, Decided: 5, State: "подтверждено"}, got)
}

// Подтверждение, которое журнал отдал повтором ключа под замком, карту не проверяет и не пишет, файлы не догоняют.
func TestDecideMapChange_ReplayedInJournal(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	saved := 0
	arrangeDecide(m, confirmHash, &exchange.Stamp{By: "агент", At: loadedAt})
	arrangeConfirmCollision(m, &exchange.MapEdit{Pull: pulled, Items: confirmed, Source: edited, Save: saveIn(t, &saved)}, nil)
	out := &exchange.EditMapOutput{N: 9, Items: placedOf(confirmed...), Version: 9, Replayed: true}
	m.changes.EXPECT().Decide(mock.MatchedBy(pgkit.InTx), exchange.DecideInput{
		ProjectID: "p1", Slug: "clinic", N: 5, RequestID: requestID, Hash: confirmHash, Drafts: []exchange.Draft{
			{At: "2025-12-31T05:30:00Z", By: "агент", Action: "pull", Items: pulled},
			{At: "2026-01-01T12:00:00Z", By: "Аналитик", Action: "confirm", Items: confirmed},
		},
	}).Return(out, nil).Once()
	arrangePlaced(m, confirmed)

	got, err := uc.DecideMapChange(identitytest.Admin("a1"), decideConfirm)

	require.NoError(t, err)
	require.Equal(t, &exchange.DecideMapOutput{Change: *out, Decided: 5, State: "подтверждено"}, got)
	require.Zero(t, saved)
}

// Не админ и запрос без личности — отказ до портов; агент столкновений не разбирает; ключ не UUID и решение не из
// словаря — отказ до журнала.
func TestDecideMapChange_Refused(t *testing.T) {
	t.Parallel()
	for ctx, reason := range map[context.Context]string{identitytest.Client("u1"): "admin only", context.Background(): "no identity"} {
		uc, _ := newUC(t)
		_, err := uc.DecideMapChange(ctx, decideConfirm)
		var forbidden *policy.ForbiddenError
		require.ErrorAs(t, err, &forbidden)
		require.Equal(t, reason, forbidden.Reason)
	}
	uc, _ := newUC(t)
	_, err := uc.DecideMapChange(identitytest.With(identity.Identity{UserID: "a1", Role: identity.RoleAdmin, Agent: true}), decideConfirm)
	require.ErrorIs(t, err, exchange.ErrAgentCannotDecide)
	bad := decideConfirm
	bad.RequestID = "r1"
	_, err = uc.DecideMapChange(identitytest.Admin("a1"), bad)
	require.ErrorIs(t, err, exchange.ErrInvalidRequestID)
	bad = decideConfirm
	bad.Decision = "undo"
	_, err = uc.DecideMapChange(identitytest.Admin("a1"), bad)
	require.ErrorIs(t, err, exchange.ErrInvalidEdit)
}

// Ошибка любого шага — ошибка разбора: подпись, замок папки, выгрузка базы, сверка папки, повтор ключа, журнал, расчёт
// подтверждения, перенос без отметки загрузки, запись разбора, проверка утилитой, запись карты и места ответа.
func TestDecideMapChange_Fails(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	confirmEdit := func(t *testing.T, save exchange.Save) *exchange.MapEdit {
		t.Helper()
		return &exchange.MapEdit{Pull: []exchange.ChangeItem{}, Items: confirmed, Source: edited, Save: save}
	}
	decided := func(m ucMocks) {
		m.changes.EXPECT().Decide(mock.Anything, mock.Anything).Return(&exchange.EditMapOutput{N: 8, Items: placedOf(confirmed...), Version: 8}, nil).Once()
	}
	tests := []struct {
		name    string
		arrange func(t *testing.T, m ucMocks)
		want    error
	}{
		{"signature", func(_ *testing.T, m ucMocks) {
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("", exchange.ErrNoSignature).Once()
		}, exchange.ErrNoSignature},
		{"folder lock", func(_ *testing.T, m ucMocks) {
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, failure).Once()
		}, failure},
		{"export", func(_ *testing.T, m ucMocks) {
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(true, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		}, failure},
		{"folder gate", func(_ *testing.T, m ucMocks) {
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
			arrangeLock(m)
			m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(nil, exchange.ErrStaleView).Once()
		}, exchange.ErrStaleView},
		{"request", func(_ *testing.T, m ucMocks) {
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
			arrangeLock(m)
			m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(nil, nil).Once()
			m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, confirmHash).Return(nil, exchange.ErrRequestReused).Once()
		}, exchange.ErrRequestReused},
		{"journal", func(_ *testing.T, m ucMocks) {
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
			arrangeLock(m)
			m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, exchange.MapExport{Source: baseSource, Changes: baseChanges}).Return(nil, nil).Once()
			m.changes.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, confirmHash).Return(nil, nil).Once()
			m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		}, failure},
		{"replay", func(_ *testing.T, m ucMocks) {
			arrangeDecide(m, confirmHash, nil)
			m.changes.EXPECT().Replay(mock.Anything, "p1", "clinic", "Аналитик", 7).Return(nil, failure).Once()
		}, failure},
		{"confirm", func(_ *testing.T, m ucMocks) {
			arrangeDecide(m, confirmHash, nil)
			arrangeConfirmCollision(m, nil, exchange.ErrMapStable)
		}, exchange.ErrMapStable},
		{"pull without a load stamp", func(t *testing.T, m ucMocks) {
			arrangeDecide(m, confirmHash, nil)
			arrangeConfirmCollision(m, &exchange.MapEdit{Pull: pulled, Items: confirmed, Source: edited, Save: saveIn(t, new(int))}, nil)
		}, exchange.ErrFilesDiverged},
		{"decide", func(t *testing.T, m ucMocks) {
			arrangeDecide(m, confirmHash, nil)
			arrangeConfirmCollision(m, confirmEdit(t, saveIn(t, new(int))), nil)
			m.changes.EXPECT().Decide(mock.Anything, mock.Anything).Return(nil, exchange.ErrChangeDecided).Once()
		}, exchange.ErrChangeDecided},
		{"layer check", func(t *testing.T, m ucMocks) {
			arrangeDecide(m, confirmHash, nil)
			arrangeConfirmCollision(m, confirmEdit(t, saveIn(t, new(int))), nil)
			decided(m)
			m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return([]byte("context: 1\n"), nil).Once()
			m.strategy.EXPECT().CheckEdit(mock.Anything, "p1", "clinic", edited, []byte("context: 1\n")).Return(nil, exchange.ErrEditCheckFailed).Once()
		}, exchange.ErrEditCheckFailed},
		{"map save", func(t *testing.T, m ucMocks) {
			arrangeDecide(m, confirmHash, nil)
			arrangeConfirmCollision(m, confirmEdit(t, func(context.Context) error { return failure }), nil)
			decided(m)
			arrangeCheck(m)
		}, failure},
		{"places", func(t *testing.T, m ucMocks) {
			arrangeDecide(m, confirmHash, nil)
			arrangeConfirmCollision(m, confirmEdit(t, saveIn(t, new(int))), nil)
			decided(m)
			arrangeCheck(m)
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
			m.journal.EXPECT().Placed(mock.Anything, "p1", "clinic", confirmed).Return(nil, failure).Once()
		}, failure},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			tc.arrange(t, m)

			got, err := uc.DecideMapChange(identitytest.Admin("a1"), decideConfirm)

			require.ErrorIs(t, err, tc.want)
			require.Nil(t, got)
		})
	}
}

// Подтверждение рвёт ссылки карты: кто ссылается — в логе с адресом карты, ответ — тот же отказ; разбор — в логе с
// номером столкновения, решением и правкой разбора.
func TestDecideMapChange_Logged(t *testing.T) {
	t.Parallel()
	rec := logtest.Capture()
	uc, m := newLoggedUC(t, rec)
	arrangeDecide(m, confirmHash, nil)
	arrangeConfirmCollision(m, nil, fmt.Errorf("%w: zone z2: no node 1", exchange.ErrBrokenReference))

	_, err := uc.DecideMapChange(identitytest.Admin("a1"), decideConfirm)

	require.ErrorIs(t, err, exchange.ErrBrokenReference)
	entry, ok := rec.Find(slog.LevelWarn, "map change decision refused: broken references")
	require.True(t, ok)
	require.Contains(t, entry.Str("reason"), "zone z2: no node 1")
	require.Equal(t, []string{"p1", "clinic"}, []string{entry.Str("project_id"), entry.Str("map")})

	rec = logtest.Capture()
	uc, m = newLoggedUC(t, rec)
	arrangeDecide(m, rejectHash, nil)
	m.changes.EXPECT().Decide(mock.Anything, mock.Anything).Return(&exchange.EditMapOutput{N: 8, Items: placedOf(incoming...), Version: 8}, nil).Once()
	m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
	arrangePlaced(m, incoming)
	reject := decideConfirm
	reject.Decision = "reject"

	_, err = uc.DecideMapChange(identitytest.Admin("a1"), reject)

	require.NoError(t, err)
	entry, ok = rec.Find(slog.LevelInfo, "map change decided")
	require.True(t, ok)
	require.Equal(t, []string{"p1", "clinic", "reject"}, []string{entry.Str("project_id"), entry.Str("map"), entry.Str("decision")})
	_, warned := rec.Find(slog.LevelWarn, "map change decision refused: broken references")
	require.False(t, warned)
}
