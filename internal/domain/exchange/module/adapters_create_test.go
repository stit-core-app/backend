// White-box (package module): адаптеры новой карты поверх настоящих Trusted поставщиков — маппинг полей, транзакция
// вызывающего и каждая ошибка вызываемых методов.
package module

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/mapfile"
	xpmmocks "git.stit.tech/stit-core-app/backend/internal/domain/xpm/mocks"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

// Папка новой карты — через project.Trusted в транзакции вызывающего: правимая, файлы отстают от базы; проект в
// архиве — ErrProjectArchived exchange.
func TestProjectAdapter_Create(t *testing.T) {
	t.Parallel()
	a, m := newProjectPorts(t)
	fresh, err := project.NewMapFolder("p1", "zapis-k-vrachu", project.AccessEditable, "")
	require.NoError(t, err)
	m.projects.EXPECT().GetByID(mock.MatchedBy(pgkit.InTx), "p1").Return(acme, nil).Once()
	m.folders.EXPECT().Insert(mock.MatchedBy(pgkit.InTx), fresh).Return(nil).Once()
	m.folders.EXPECT().Update(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(f *project.MapFolder) bool {
		return f.Slug == "zapis-k-vrachu" && f.Access == project.AccessEditable && f.Sync == project.SyncBehind
	})).Return(nil).Once()

	require.NoError(t, a.Create(pgkit.WithTestTx(context.Background()), "p1", "zapis-k-vrachu"))

	archived := *acme
	archived.State = project.StateArchived
	a, m = newProjectPorts(t)
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(&archived, nil).Once()
	err = a.Create(context.Background(), "p1", "zapis-k-vrachu")
	require.ErrorIs(t, err, exchange.ErrProjectArchived)
	require.NotErrorIs(t, err, project.ErrProjectArchived)
}

// Новая карта через xpm.Trusted: адрес мимо занятых, элементы первой правки — в типах exchange, файл карты — по схеме
// слоя, запись карты — возвращённой Save в транзакции вызывающего.
func TestMapsAdapter_NewMap(t *testing.T) {
	t.Parallel()
	repo := xpmmocks.NewMockMapRepository(t)
	a := newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: mapfile.New()}))
	repo.EXPECT().Save(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(m *xpm.Map) bool {
		return m.ProjectID == "p1" && m.Slug == "zapis-k-vrachu-2" && m.Name == "Запись к врачу"
	})).Return(nil).Once()

	got, err := a.NewMap(context.Background(), "p1", []string{"zapis-k-vrachu"}, exchange.CreateMapInput{
		ProjectID: "p1", Name: "Запись к врачу", Modality: "как есть", Actor: "Пациент", Purpose: "Найти потери",
		Start: "Звонок", End: "Приём", Context: "Клиника", Pair: "zapis-k-vrachu", RequestID: "r1",
	})

	require.NoError(t, err)
	require.Equal(t, "zapis-k-vrachu-2", got.Slug)
	require.Len(t, got.Items, 2)
	require.Equal(t, []string{"xpm:map:zapis-k-vrachu-2", "xpm:lane:zapis-k-vrachu-2/patsient"}, []string{got.Items[0].Ref, got.Items[1].Ref})
	require.Equal(t, []string{"добавление", "добавление"}, []string{got.Items[0].Op, got.Items[1].Op})
	require.JSONEq(t, `{"name":"Запись к врачу","purpose":"Найти потери","modality":"как есть","pair":"zapis-k-vrachu",`+
		`"boundary":{"start":"Звонок","end":"Приём"},"status":"draft","context":"Клиника"}`, string(got.Items[0].After))
	require.JSONEq(t, `{"id":"patsient","name":"Пациент","kind":"актор"}`, string(got.Items[1].After))
	tree, err := mapfile.New().Tree(got.Source)
	require.NoError(t, err)
	require.Equal(t, []any{map[string]any{"id": "patsient", "name": "Пациент", "kind": "актор"}}, tree["lanes"])
	require.NoError(t, got.Save(pgkit.WithTestTx(context.Background())))
}

// Ошибки NewMap — свои sentinel'ы exchange: почему карта не по схеме — в тексте для лога; запись карты — как у
// загрузки; сбой — как есть.
func TestMapsAdapter_NewMapErrors(t *testing.T) {
	t.Parallel()
	require.Equal(t, []error{xpm.ErrInvalidMap}, xpm.TrustedErrors["NewMap"])
	repo := xpmmocks.NewMockMapRepository(t)
	a := newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: mapfile.New()}))

	_, err := a.NewMap(context.Background(), "p1", nil, exchange.CreateMapInput{Name: "«!»", Modality: "как есть"})
	require.ErrorIs(t, err, exchange.ErrInvalidMap)
	require.NotErrorIs(t, err, xpm.ErrInvalidMap)
	require.ErrorContains(t, err, "«!»", "why the map is refused stays for the log")

	codec := xpmmocks.NewMockMapCodec(t)
	failure := errors.New("disk full")
	codec.EXPECT().New(mock.Anything, "potrebitel").Return(nil, failure).Once()
	_, err = newMapsAdapter(xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: codec})).NewMap(context.Background(), "p1", nil,
		exchange.CreateMapInput{Name: "Отгрузка", Modality: "как есть"})
	require.Equal(t, failure, err)

	repo.EXPECT().Save(mock.Anything, mock.Anything).Return(xpm.ErrNotFound).Once()
	got, err := a.NewMap(context.Background(), "p1", nil, exchange.CreateMapInput{Name: "Отгрузка", Modality: "как есть"})
	require.NoError(t, err)
	require.ErrorIs(t, got.Save(context.Background()), exchange.ErrNotFound)
}

// Карта по ключу запроса проекта — через journal.Trusted: ключа нет — пусто, тот же отпечаток — адрес, другой —
// ErrRequestReused exchange; сбой — как есть.
func TestJournalsAdapter_Created(t *testing.T) {
	t.Parallel()
	require.Equal(t, []error{journal.ErrRequestReused}, journal.TrustedErrors["Created"])
	a, repo, _ := newJournalsPorts(t)
	failure := errors.New("db down")
	repo.EXPECT().ProjectRequest(mock.Anything, "p1", "r1").Return("zapis-k-vrachu", 1, "h1", nil).Twice()
	repo.EXPECT().ProjectRequest(mock.Anything, "p1", "r2").Return("", 0, "", journal.ErrNotFound).Once()
	repo.EXPECT().ProjectRequest(mock.Anything, "p1", "r3").Return("", 0, "", failure).Once()
	ctx := context.Background()

	slug, err := a.Created(ctx, "p1", "r1", "h1")
	require.NoError(t, err)
	require.Equal(t, "zapis-k-vrachu", slug)
	_, err = a.Created(ctx, "p1", "r1", "h2")
	require.ErrorIs(t, err, exchange.ErrRequestReused)
	require.NotErrorIs(t, err, journal.ErrRequestReused)
	slug, err = a.Created(ctx, "p1", "r2", "h1")
	require.NoError(t, err)
	require.Empty(t, slug)
	_, err = a.Created(ctx, "p1", "r3", "h1")
	require.Equal(t, failure, err)
}
