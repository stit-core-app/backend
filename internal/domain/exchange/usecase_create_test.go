package exchange_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

// createHash — отпечаток тела newMap: sha256 названия операции и полей окна в кавычках Go; отпечаток хранится у ключа
// запроса, и правило его счёта — контракт с базой.
const createHash = "faa39141fc1c56249cdd5db3dcf9956e8497d7bd97bc910d42c79fc829a972cc"

var (
	newMap = exchange.CreateMapInput{
		ProjectID: "p1", Name: "Запись к врачу", Modality: "как есть", Purpose: "Найти потери", RequestID: requestID,
	}
	newSource  = []byte("xpm: 4\nmap:\n  name: Запись к врачу\n")
	newChanges = []byte("changes:\n  - n: 1\n")
	newItems   = []exchange.ChangeItem{{Ref: "xpm:map:zapis-k-vrachu-2", Op: "добавление", After: json.RawMessage(`{"name":"Запись к врачу"}`)}}
	newFolder  = exchange.Folder{Slug: "zapis-k-vrachu-2", Access: "editable", Sync: "behind"}
	newCard    = &exchange.MapCard{
		Summary:  exchange.MapSummary{Slug: "zapis-k-vrachu-2", Name: "Запись к врачу", Status: "draft", Version: 1, Folder: newFolder},
		Modality: "как есть", Purpose: "Найти потери", Last: &exchange.Edit{At: "2026-01-01T12:00:00Z", By: "Аналитик"},
	}
)

// arrangeCreate — новая карта по шагам до шага fail: на нём порт отдаёт err и дальше ничего не зовут; fail пусто —
// все шаги до проверки итога включительно проходят, а проверка зовёт checked. saved — сколько раз позвали запись
// журнала и карты (только в транзакции).
func arrangeCreate(t *testing.T, m ucMocks, fail string, err error, saved *int, checked func(mock.Arguments)) {
	t.Helper()
	inTx := mock.MatchedBy(pgkit.InTx)
	notInTx := mock.MatchedBy(func(ctx context.Context) bool { return !pgkit.InTx(ctx) })
	saveOr := func(step string) exchange.Save {
		if fail == step {
			return func(context.Context) error { return err }
		}
		return saveIn(t, saved)
	}
	steps := []struct {
		name    string
		arrange func(err error)
	}{
		{"created", func(err error) {
			m.changes.EXPECT().Created(notInTx, "p1", requestID, createHash).Return("", err).Once()
		}},
		{"signature", func(err error) {
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", err).Once()
		}},
		{"fork maps", func(err error) {
			m.strategy.EXPECT().Maps(notInTx, "p1").Return([]string{"zapis-k-vrachu"}, err).Once()
		}},
		{"folders", func(err error) {
			m.folders.EXPECT().List(notInTx, "p1").Return([]exchange.Folder{{Slug: "clinic"}}, err).Once()
		}},
		{"new map", func(err error) {
			created := &exchange.CreatedMap{Slug: "zapis-k-vrachu-2", Items: newItems, Source: newSource, Save: saveOr("map save")}
			if err != nil {
				created = nil
			}
			m.editor.EXPECT().NewMap(notInTx, "p1", []string{"zapis-k-vrachu", "clinic"}, newMap).Return(created, err).Once()
		}},
		{"journal", func(err error) {
			m.journals.EXPECT().PrepareJournal(notInTx, "p1", "zapis-k-vrachu-2", []byte(nil)).Return(saveOr("journal save"), err).Once()
		}},
		{"folder", func(err error) { m.folders.EXPECT().Create(inTx, "p1", "zapis-k-vrachu-2").Return(err).Once() }},
		{"journal save", func(error) {}},
		{"record", func(err error) {
			m.changes.EXPECT().Record(inTx, exchange.RecordInput{
				ProjectID: "p1", Slug: "zapis-k-vrachu-2", RequestID: requestID, Hash: createHash, Drafts: []exchange.Draft{
					{At: "2026-01-01T12:00:00Z", By: "Аналитик", Action: "add", Items: newItems},
				},
			}).Return(&exchange.EditMapOutput{N: 1, Version: 1}, err).Once()
		}},
		{"changes file", func(err error) {
			m.changes.EXPECT().File(inTx, "p1", "zapis-k-vrachu-2").Return(newChanges, err).Once()
		}},
		{"check", func(err error) {
			m.strategy.EXPECT().CheckEdit(inTx, "p1", "zapis-k-vrachu-2", newSource, newChanges).Return(nil, err).Once().
				Run(checked)
		}},
		{"map save", func(error) {}},
	}
	for _, s := range steps {
		if s.name == fail {
			s.arrange(err)
			return
		}
		s.arrange(nil)
	}
}

// arrangeCard — карточка карты zapis-k-vrachu-2 после записи: папки проекта, карта по умолчанию и головы карты и журнала.
func arrangeCard(m ucMocks) {
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "clinic"}, newFolder}, nil).Once()
	m.builtin.EXPECT().Default(mock.Anything).Return(nil, nil).Once()
	m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{"zapis-k-vrachu-2"}).Return(map[string]exchange.MapHead{
		"zapis-k-vrachu-2": {Name: "Запись к врачу", Status: "draft", Modality: "как есть", Purpose: "Найти потери"},
	}, nil).Once()
	m.journal.EXPECT().Heads(mock.Anything, "p1", []string{"zapis-k-vrachu-2"}).Return(map[string]exchange.JournalHead{
		"zapis-k-vrachu-2": {Version: 1, At: "2026-01-01T12:00:00Z", By: "Аналитик"},
	}, nil).Once()
}

// Новая карта: адрес мимо карт проекта в файлах форка и в базе; папка, журнал с первой правкой add с подписью и
// временем часов, проверка итога утилитой слоя и карта — одной транзакцией. После записи файлы карты догоняют базу
// своей транзакцией, даже если клиент оборвал запрос; ответ — карточка новой карты.
func TestCreateMap(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	saved := 0
	ctx, cancel := context.WithCancel(identitytest.Admin("a1"))
	arrangeCreate(t, m, "", nil, &saved, func(mock.Arguments) { cancel() })
	alive := mock.MatchedBy(func(ctx context.Context) bool { return pgkit.InTx(ctx) && ctx.Err() == nil })
	begin := m.folders.EXPECT().BeginFilesWrite(alive, "p1", "zapis-k-vrachu-2").Return(true, nil).Once()
	m.mapRead.EXPECT().Map(alive, "p1", "zapis-k-vrachu-2").Return(&exchange.Map{Source: newSource}, nil).Once().NotBefore(begin)
	m.changes.EXPECT().File(alive, "p1", "zapis-k-vrachu-2").Return(newChanges, nil).Once().NotBefore(begin)
	m.posts.EXPECT().File(alive, "p1", "zapis-k-vrachu-2").Return(nil, nil).Once().NotBefore(begin)
	m.findings.EXPECT().Export(alive, "p1", "zapis-k-vrachu-2").Return(nil, nil).Once().NotBefore(begin)
	m.folders.EXPECT().WriteFiles(alive, "p1", "zapis-k-vrachu-2", exchange.MapExport{Source: newSource, Changes: newChanges}, now).
		Return(true, nil).Once()
	arrangeCard(m)

	card, err := uc.CreateMap(ctx, newMap)

	require.NoError(t, err)
	require.Equal(t, newCard, card)
	require.Equal(t, 2, saved, "the journal and the map are written in the transaction")
}

// Повтор ключа запроса с тем же телом — та же карта без записи.
func TestCreateMap_Replayed(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.changes.EXPECT().Created(mock.Anything, "p1", requestID, createHash).Return("zapis-k-vrachu-2", nil).Once()
	arrangeCard(m)

	card, err := uc.CreateMap(identitytest.Admin("a1"), newMap)

	require.NoError(t, err)
	require.Equal(t, newCard, card)
}

// Другое значение любого поля окна — другой отпечаток тела, и значение одного поля не выдаётся за другое: журнал
// отвечает на повтор ключа отказом.
func TestCreateMap_BodyHash(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		change func(in *exchange.CreateMapInput)
	}{
		{"name", func(in *exchange.CreateMapInput) { in.Name = "Запись к врачу онлайн" }},
		{"modality", func(in *exchange.CreateMapInput) { in.Modality = "как будет" }},
		{"actor", func(in *exchange.CreateMapInput) { in.Actor = "Пациент" }},
		{"purpose", func(in *exchange.CreateMapInput) { in.Purpose = "" }},
		{"start", func(in *exchange.CreateMapInput) { in.Start = "Звонок" }},
		{"end", func(in *exchange.CreateMapInput) { in.End = "Приём" }},
		{"context", func(in *exchange.CreateMapInput) { in.Context = "Клиника" }},
		{"pair", func(in *exchange.CreateMapInput) { in.Pair = "zapis-k-vrachu" }},
		{"shift", func(in *exchange.CreateMapInput) { in.Actor, in.Purpose = in.Purpose, "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			other := newMap
			tc.change(&other)
			uc, m := newUC(t)
			m.changes.EXPECT().Created(mock.Anything, "p1", requestID, mock.MatchedBy(func(hash string) bool {
				return len(hash) == 64 && hash != createHash
			})).Return("", exchange.ErrRequestReused).Once()

			got, err := uc.CreateMap(identitytest.Admin("a1"), other)

			require.ErrorIs(t, err, exchange.ErrRequestReused)
			require.Nil(t, got)
		})
	}
}

// Не админ и запрос без личности — отказ до портов; агент — свой отказ: правки агента кабинет пока не принимает; ключ
// запроса не UUID — отказ до журнала.
func TestCreateMap_Refused(t *testing.T) {
	t.Parallel()
	for _, ctx := range []context.Context{identitytest.Client("u1"), context.Background()} {
		uc, _ := newUC(t)
		_, err := uc.CreateMap(ctx, newMap)
		var forbidden *policy.ForbiddenError
		require.ErrorAs(t, err, &forbidden)
	}
	uc, _ := newUC(t)
	_, err := uc.CreateMap(identitytest.With(identity.Identity{UserID: "a1", Role: identity.RoleAdmin, Agent: true}), newMap)
	require.ErrorIs(t, err, exchange.ErrAgentEditsDisabled)

	bad := newMap
	bad.RequestID = "r1"
	_, err = uc.CreateMap(identitytest.Admin("a1"), bad)
	require.ErrorIs(t, err, exchange.ErrInvalidRequestID)
}

// Ошибка любого шага — ошибка новой карты, файлы не пишутся: ключ запроса, подпись, карты форка, папки в базе, расчёт
// карты, журнал, папка, запись журнала, правка, файл правок, проверка итога утилитой слоя и запись карты.
func TestCreateMap_Fails(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"created", failure},
		{"signature", exchange.ErrNoSignature},
		{"fork maps", exchange.ErrStrategyUnavailable},
		{"folders", failure},
		{"new map", exchange.ErrInvalidMap},
		{"journal", failure},
		{"folder", exchange.ErrProjectArchived},
		{"journal save", failure},
		{"record", failure},
		{"changes file", failure},
		{"check", exchange.ErrEditCheckFailed},
		{"map save", failure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			saved := 0
			arrangeCreate(t, m, tc.name, tc.err, &saved, nil)

			card, err := uc.CreateMap(identitytest.Admin("a1"), newMap)

			require.ErrorIs(t, err, tc.err)
			require.Nil(t, card)
		})
	}
}

// Карточка после записи или повтора: папки не прочесть, папки карты нет, карту по умолчанию или головы не прочесть —
// ошибка.
func TestCreateMap_CardFails(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	for _, tc := range []struct {
		name    string
		arrange func(m ucMocks)
		want    error
	}{
		{"folders", func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return(nil, failure).Once()
		}, failure},
		{"no folder", func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "clinic"}}, nil).Once()
		}, exchange.ErrMapNotFound},
		{"default", func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{newFolder}, nil).Once()
			m.builtin.EXPECT().Default(mock.Anything).Return(nil, failure).Once()
		}, failure},
		{"heads", func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{newFolder}, nil).Once()
			m.builtin.EXPECT().Default(mock.Anything).Return(nil, nil).Once()
			m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{"zapis-k-vrachu-2"}).Return(nil, failure).Once()
		}, failure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			m.changes.EXPECT().Created(mock.Anything, "p1", requestID, createHash).Return("zapis-k-vrachu-2", nil).Once()
			tc.arrange(m)

			card, err := uc.CreateMap(identitytest.Admin("a1"), newMap)

			require.ErrorIs(t, err, tc.want)
			require.Nil(t, card)
		})
	}
}
