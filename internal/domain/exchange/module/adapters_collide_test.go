package module

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/mapfile"
	xpmmocks "git.stit.tech/stit-core-app/backend/internal/domain/xpm/mocks"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

// passport — паспорт карты tiny правкой журнала: остальное карте даёт перенос.
var passport = []exchange.ChangeItem{{
	Ref: "xpm:map:clinic", Op: "добавление", After: json.RawMessage(`{"name":"Запись","modality":"как есть","status":"draft"}`),
}}

// Правка на карте, какой её видел автор, через xpm.Trusted: вид и перенос — в типах xpm, элементы и перенос — в типах
// exchange; карту в базе расчёт не меняет. Нет карты — ErrMapNotFound.
func TestMapsAdapter_PlanView(t *testing.T) {
	t.Parallel()
	repo := xpmmocks.NewMockMapRepository(t)
	a := newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: mapfile.New()}))
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{ProjectID: "p1", Slug: "clinic", Source: []byte(tiny)}, nil).Once()

	got, err := a.PlanView(context.Background(), exchange.MapEditInput{
		ProjectID: "p1", Slug: "clinic", Action: "edit", Ref: "xpm:point:clinic/1", Field: "note", Value: json.RawMessage(`"со слов"`),
		Journal: passport, Taken: []string{"xpm:map:clinic"}, View: passport,
	})

	require.NoError(t, err)
	require.Equal(t, []exchange.ChangeItem{{Ref: "xpm:point:clinic/1", Field: "note", Op: "добавление", After: json.RawMessage(`"со слов"`)}}, got.Items)
	require.Equal(t, []string{"xpm:lane:clinic/patient", "xpm:point:clinic/1"}, []string{got.Pull[0].Ref, got.Pull[1].Ref})
	require.Nil(t, got.Source, "the map in the base stays")
	require.Nil(t, got.Save)

	seen := []exchange.ChangeItem{{
		Ref: "xpm:map:clinic", Op: "добавление", After: json.RawMessage(`{"name":"Запись к врачу","modality":"как есть","status":"draft"}`),
	}}
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{ProjectID: "p1", Slug: "clinic", Source: []byte(tiny)}, nil).Once()
	named, err := a.PlanView(context.Background(), exchange.MapEditInput{
		ProjectID: "p1", Slug: "clinic", Action: "edit", Ref: "xpm:map:clinic", Field: "name", Value: json.RawMessage(`"Запись онлайн"`),
		Journal: passport, Taken: []string{"xpm:map:clinic"}, View: seen,
	})
	require.NoError(t, err)
	require.JSONEq(t, `"Запись к врачу"`, string(named.Items[0].Before), "the edit is planned on the map the author saw")

	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, xpm.ErrNotFound).Once()
	_, err = a.PlanView(context.Background(), exchange.MapEditInput{ProjectID: "p1", Slug: "clinic"})
	require.ErrorIs(t, err, exchange.ErrMapNotFound)
}

// Подтверждение столкновения через xpm.Trusted: пришедшее — в типах xpm, ответ — место сейчас до и пришедшее после.
func TestMapsAdapter_EditMap_Confirm(t *testing.T) {
	t.Parallel()
	repo := xpmmocks.NewMockMapRepository(t)
	a := newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: mapfile.New()}))
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{ProjectID: "p1", Slug: "clinic", Source: []byte(tiny)}, nil).Once()

	got, err := a.EditMap(context.Background(), exchange.MapEditInput{
		ProjectID: "p1", Slug: "clinic", Action: "confirm", Ref: "xpm:map:clinic", Journal: passport, Taken: []string{"xpm:map:clinic"},
		Incoming: []exchange.ChangeItem{{
			Ref: "xpm:point:clinic/1", Field: "name", Op: "изменение", Before: json.RawMessage(`"Звонок?"`), After: json.RawMessage(`"Звонок врачу"`),
		}},
	})

	require.NoError(t, err)
	require.Equal(t, []exchange.ChangeItem{{
		Ref: "xpm:point:clinic/1", Field: "name", Op: "изменение", Before: json.RawMessage(`"Звонок"`), After: json.RawMessage(`"Звонок врачу"`),
	}}, got.Items)
}

// Места элементов на карте сейчас через xpm.Trusted: поле, элемента нет — nil, у перестановки первой дорожки — null.
// Нет карты — ErrMapNotFound.
func TestMapsAdapter_Values(t *testing.T) {
	t.Parallel()
	repo := xpmmocks.NewMockMapRepository(t)
	a := newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: mapfile.New()}))
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{ProjectID: "p1", Slug: "clinic", Source: []byte(tiny)}, nil).Once()

	got, err := a.Values(context.Background(), "p1", "clinic", []exchange.ChangeItem{
		{Ref: "xpm:point:clinic/1", Field: "name", Op: "изменение"},
		{Ref: "xpm:point:clinic/9", Op: "удаление"},
		{Ref: "xpm:lane:clinic/patient", Op: "перестановка"},
	})

	require.NoError(t, err)
	require.Equal(t, []json.RawMessage{json.RawMessage(`"Звонок"`), nil, json.RawMessage(`null`)}, got)

	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, xpm.ErrNotFound).Once()
	_, err = a.Values(context.Background(), "p1", "clinic", nil)
	require.ErrorIs(t, err, exchange.ErrMapNotFound)
}

// Столкнётся ли правка — через journal.Trusted: элементы — в типах journal, версия автора — как есть.
func TestJournalsAdapter_Collides(t *testing.T) {
	t.Parallel()
	a, repo, _ := newJournalsPorts(t)
	name := journal.Item{Ref: "xpm:point:clinic/1", Field: "name", Op: journal.OpChange, Before: json.RawMessage(`"a"`), After: json.RawMessage(`"b"`)}
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&journal.Journal{ID: "j1", Slug: "clinic", Changes: []journal.Change{
		{N: 1, At: "2026-01-01T12:00:00Z", By: "Аналитик", Action: "edit", Refs: []string{name.Ref}, Items: []journal.Item{name}},
		{N: 2, At: "2026-01-01T12:01:00Z", By: "Врач", Action: "edit", Refs: []string{name.Ref}, Items: []journal.Item{name}},
	}}, nil).Twice()
	items := []exchange.ChangeItem{{Ref: name.Ref, Field: "name", Op: "изменение", Before: name.Before, After: name.After}}

	stale, err := a.Collides(context.Background(), "p1", "clinic", 1, items)
	require.NoError(t, err)
	require.True(t, stale, "the doctor changed the name after the version the author saw")
	fresh, err := a.Collides(context.Background(), "p1", "clinic", 2, items)
	require.NoError(t, err)
	require.False(t, fresh)
}

// Разбор через journal.Trusted: правка разбора — в типах journal, у столкновения — статус и разбор в базе и в файле
// правок; ответ — правка разбора с подписью и временем.
func TestJournalsAdapter_Decide(t *testing.T) {
	t.Parallel()
	a, repo, codec := newJournalsPorts(t)
	name := journal.Item{Ref: "xpm:point:clinic/1", Field: "name", Op: journal.OpChange, Before: json.RawMessage(`"a"`), After: json.RawMessage(`"b"`)}
	stored := &journal.Journal{ID: "j1", ProjectID: "p1", Slug: "clinic", Source: []byte("context: 1\n"), Changes: []journal.Change{
		{N: 1, At: "2026-01-01T12:00:00Z", By: "Аналитик", Action: "edit", Refs: []string{name.Ref}, Items: []journal.Item{name}},
		{N: 2, At: "2026-01-01T12:01:00Z", By: "Врач", Action: "edit", Refs: []string{name.Ref}, State: journal.StateCollision, Items: []journal.Item{name}},
	}}
	reject := journal.Change{N: 3, At: "2026-01-01T12:02:00Z", By: "Аналитик", Action: "reject", Refs: []string{name.Ref}, Items: []journal.Item{name}}
	decided := stored.Changes[1]
	decided.State, decided.Decided = journal.StateRejected, &journal.Decision{N: 3, By: "Аналитик", At: "2026-01-01T12:02:00Z"}
	repo.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(stored, nil).Once()
	repo.EXPECT().Request(mock.MatchedBy(pgkit.InTx), "j1", "r1").Return(0, "", journal.ErrNotFound).Once()
	codec.EXPECT().Decide([]byte("context: 1\n"), "xpm:map:clinic", decided, []journal.Change{reject}).Return([]byte("decided"), nil).Once()
	repo.EXPECT().Append(mock.MatchedBy(pgkit.InTx), stored, []journal.Change{reject}, "r1", "h1").Return(nil).Once()
	repo.EXPECT().SetDecided(mock.MatchedBy(pgkit.InTx), "j1", decided).Return(nil).Once()

	got, err := a.Decide(pgkit.WithTestTx(context.Background()), exchange.DecideInput{
		ProjectID: "p1", Slug: "clinic", N: 2, RequestID: "r1", Hash: "h1", Drafts: []exchange.Draft{{
			At: "2026-01-01T12:02:00Z", By: "Аналитик", Action: "reject",
			Items: []exchange.ChangeItem{{Ref: name.Ref, Field: "name", Op: "изменение", Before: name.Before, After: name.After}},
		}},
	})

	require.NoError(t, err)
	require.Equal(t, &exchange.EditMapOutput{
		N: 3, By: "Аналитик", At: "2026-01-01T12:02:00Z", Version: 3, Items: []exchange.PlacedItem{{
			ChangeItem: exchange.ChangeItem{Ref: name.Ref, Field: "name", Op: "изменение", Before: name.Before, After: name.After},
		}},
	}, got)
	require.Equal(t, "decided", string(stored.Source))
}

// Действующая правка места через journal.Trusted: последняя правка, с которой собирается карта, что меняла место, —
// столкновение не в счёт; место без правок — без неё. Нет журнала — ErrMapNotFound.
func TestJournalsAdapter_Placed(t *testing.T) {
	t.Parallel()
	a, repo, _ := newJournalsPorts(t)
	name := journal.Item{Ref: "xpm:point:clinic/1", Field: "name", Op: journal.OpChange, Before: json.RawMessage(`"a"`), After: json.RawMessage(`"b"`)}
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&journal.Journal{ID: "j1", Slug: "clinic", Changes: []journal.Change{
		{N: 1, At: "2026-01-01T12:00:00Z", By: "Аналитик", Action: "edit", Refs: []string{name.Ref}, Items: []journal.Item{name}},
		{N: 2, At: "2026-01-01T12:01:00Z", By: "Врач", Action: "edit", Refs: []string{name.Ref}, State: journal.StateCollision, Items: []journal.Item{name}},
	}}, nil).Once()
	items := []exchange.ChangeItem{
		{Ref: name.Ref, Field: "name", Op: "изменение", Before: name.Before, After: name.After},
		{Ref: "xpm:point:clinic/2", Op: "удаление", Before: json.RawMessage(`{"id":"2"}`)},
	}

	got, err := a.Placed(context.Background(), "p1", "clinic", items)

	require.NoError(t, err)
	require.Equal(t, []exchange.PlacedItem{
		{ChangeItem: items[0], Behind: &exchange.ChangeStamp{N: 1, By: "Аналитик", At: "2026-01-01T12:00:00Z"}},
		{ChangeItem: items[1]},
	}, got)
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, journal.ErrNotFound).Once()
	_, err = a.Placed(context.Background(), "p1", "clinic", items)
	require.ErrorIs(t, err, exchange.ErrMapNotFound)
}
