package exchange_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/logtest"
)

var (
	guideFolder = exchange.Folder{Slug: "kak-rabotat", Access: "editable", Sync: "ok"}
	guideMap    = &exchange.DefaultMap{ProjectID: "b1", Folder: guideFolder}
	guideHead   = map[string]exchange.MapHead{"kak-rabotat": {Name: "Как работать со stit-core", Status: "draft", Modality: "гибрид"}}
	guideCard   = exchange.MapCard{
		Summary:  exchange.MapSummary{Slug: "kak-rabotat", Name: "Как работать со stit-core", Status: "draft", Folder: guideFolder, Default: true},
		Modality: "гибрид",
	}
)

// В проекте заказчика — только его карты: карты по умолчанию в его перечне нет, его карта с тем же адресом — своя, без
// отметки; всего — его карты.
func TestListMaps_CustomerProject(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	own := exchange.Folder{Slug: "kak-rabotat"}
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{own, clinicFolder}, nil).Once()
	m.builtin.EXPECT().Default(mock.Anything).Return(guideMap, nil).Once()
	m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{"kak-rabotat"}).
		Return(map[string]exchange.MapHead{"kak-rabotat": {Name: "Как работаем мы", Status: "draft"}}, nil).Once()
	m.journal.EXPECT().Heads(mock.Anything, "p1", []string{"kak-rabotat"}).Return(map[string]exchange.JournalHead{"kak-rabotat": {}}, nil).Once()

	list, total, err := uc.ListMaps(identitytest.Admin("a1"), "p1", paging.Page{Number: 1, Size: 1})

	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Equal(t, []exchange.MapCard{{Summary: exchange.MapSummary{Slug: "kak-rabotat", Name: "Как работаем мы", Status: "draft", Folder: own}}}, list)
}

// Во встроенном проекте stit-core карта по умолчанию — своя карта с отметкой, по порядку папок.
func TestListMaps_BuiltinProject(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	zapis := exchange.Folder{Slug: "zapis-k-vrachu", Access: "editable", Sync: "ok"}
	m.folders.EXPECT().List(mock.Anything, "b1").Return([]exchange.Folder{guideFolder, zapis}, nil).Once()
	m.builtin.EXPECT().Default(mock.Anything).Return(guideMap, nil).Once()
	heads := map[string]exchange.MapHead{"kak-rabotat": guideHead["kak-rabotat"], "zapis-k-vrachu": {Name: "Запись к врачу", Status: "draft"}}
	m.mapRead.EXPECT().Heads(mock.Anything, "b1", []string{"kak-rabotat", "zapis-k-vrachu"}).Return(heads, nil).Once()
	m.journal.EXPECT().Heads(mock.Anything, "b1", []string{"kak-rabotat", "zapis-k-vrachu"}).
		Return(map[string]exchange.JournalHead{"kak-rabotat": {}, "zapis-k-vrachu": {}}, nil).Once()

	list, total, err := uc.ListMaps(identitytest.Admin("a1"), "b1", paging.Page{})

	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Equal(t, []exchange.MapCard{guideCard, {Summary: exchange.MapSummary{Slug: "zapis-k-vrachu", Name: "Запись к врачу", Status: "draft", Folder: zapis}}}, list)
}

// Карту по умолчанию не прочесть — отказ перечня до чтения карт.
func TestListMaps_DefaultRefused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	uc, m := newUC(t)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
	m.builtin.EXPECT().Default(mock.Anything).Return(nil, failure).Once()

	_, _, err := uc.ListMaps(identitytest.Admin("a1"), "p1", paging.Page{})

	require.ErrorIs(t, err, failure)
}

// Карта целиком: отметка карты по умолчанию — только у неё во встроенном проекте; карту по умолчанию не прочесть —
// отказ.
func TestGetMap_Default(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		project, slug string
		folder        exchange.Folder
		want          bool
	}{
		{"b1", "kak-rabotat", guideFolder, true},
		{"b1", "zapis-k-vrachu", exchange.Folder{Slug: "zapis-k-vrachu"}, false},
		{"p1", "kak-rabotat", exchange.Folder{Slug: "kak-rabotat"}, false},
	} {
		t.Run(tc.project+"/"+tc.slug, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			m.folders.EXPECT().List(mock.Anything, tc.project).Return([]exchange.Folder{tc.folder}, nil).Once()
			m.builtin.EXPECT().Default(mock.Anything).Return(guideMap, nil).Once()
			m.journal.EXPECT().Journal(mock.Anything, tc.project, tc.slug).Return(&exchange.Journal{}, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, tc.project, tc.slug).Return(clinicMap, nil).Once()
			m.threads.EXPECT().Head(mock.Anything, tc.project, tc.slug).Return(exchange.CommentsHead{}, nil).Once()

			view, err := uc.GetMap(identitytest.Admin("a1"), tc.project, tc.slug)

			require.NoError(t, err)
			require.Equal(t, tc.want, view.Summary.Default)
		})
	}
	uc, m := newUC(t)
	failure := errors.New("db down")
	m.folders.EXPECT().List(mock.Anything, "b1").Return([]exchange.Folder{guideFolder}, nil).Once()
	m.builtin.EXPECT().Default(mock.Anything).Return(nil, failure).Once()
	_, err := uc.GetMap(identitytest.Admin("a1"), "b1", "kak-rabotat")
	require.ErrorIs(t, err, failure)
}

// Встроенные проекты на старте: заведены, карты их папок, которых нет в базе, загружены отметкой приложения — с
// проверкой утилитой и папкой встроенного проекта в одной транзакции; отказ карты — в лог, следующая грузится.
func TestLoadBuiltinProject(t *testing.T) {
	t.Parallel()
	rec := logtest.Capture()
	uc, m := newLoggedUC(t, rec)
	saved := 0
	files := []exchange.File{
		{Name: "docs/xpm/kak-rabotat/map.yaml", Data: []byte("xpm: 4\n")},
		{Name: "docs/xpm/kak-rabotat/map.comments.yaml", Data: []byte("comments: []\n")},
	}
	refused := errors.New("check failed")
	m.builtin.EXPECT().Ensure(mock.Anything).Return([]string{"b1", "c1"}, nil).Once()
	m.strategy.EXPECT().Maps(mock.Anything, "b1").Return([]string{"dozvon-v-kliniku", "kak-rabotat", "zapis-k-vrachu"}, nil).Once()
	m.strategy.EXPECT().Maps(mock.Anything, "c1").Return([]string{"zabor-biomateriala"}, nil).Once()
	m.folders.EXPECT().Loaded(mock.Anything, "c1").Return([]string{"zabor-biomateriala"}, nil).Once()
	m.folders.EXPECT().Loaded(mock.Anything, "b1").Return([]string{"zapis-k-vrachu"}, nil).Once()
	m.strategy.EXPECT().Check(mock.Anything, "b1", "dozvon-v-kliniku").Return(nil, nil, refused).Once()
	m.strategy.EXPECT().Check(mock.Anything, "b1", "kak-rabotat").Return(nil, files, nil).Once()
	notInTx := mock.MatchedBy(func(ctx context.Context) bool { return !pgkit.InTx(ctx) })
	m.journals.EXPECT().PrepareJournal(notInTx, "b1", "kak-rabotat", []byte(nil)).Return(saveIn(t, &saved), nil).Once()
	m.maps.EXPECT().PrepareMap(notInTx, "b1", "kak-rabotat", []byte("xpm: 4\n")).Return(saveIn(t, &saved), nil).Once()
	m.comments.EXPECT().PrepareComments(notInTx, "b1", "kak-rabotat", []byte("comments: []\n")).Return(saveIn(t, &saved), nil).Once()
	m.builtin.EXPECT().Record(mock.MatchedBy(pgkit.InTx), "b1", "kak-rabotat", files, exchange.Stamp{By: "приложение", At: now}).
		Return(nil).Once()

	require.NoError(t, uc.LoadBuiltinProject(context.Background()))

	require.Equal(t, 3, saved, "the journal, the map and the comments are written")
	failed, ok := rec.Find(slog.LevelWarn, "built-in map not loaded")
	require.True(t, ok)
	require.Equal(t, "dozvon-v-kliniku", failed.Str("map"))
	require.Equal(t, refused.Error(), failed.Str("error"))
	loaded, ok := rec.Find(slog.LevelInfo, "built-in map loaded")
	require.True(t, ok)
	require.Equal(t, "kak-rabotat", loaded.Str("map"))
}

// Встроенных проектов нет — ничего; не завести их, не прочесть перечень карт или папки любого из них — отказ джоба.
func TestLoadBuiltinProject_Stops(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	tests := []struct {
		name    string
		arrange func(m ucMocks)
		want    error
	}{
		{"no built-in project", func(m ucMocks) {
			m.builtin.EXPECT().Ensure(mock.Anything).Return([]string{}, nil).Once()
		}, nil},
		{"ensure", func(m ucMocks) {
			m.builtin.EXPECT().Ensure(mock.Anything).Return(nil, exchange.ErrStrategyUnavailable).Once()
		}, exchange.ErrStrategyUnavailable},
		{"maps", func(m ucMocks) {
			m.builtin.EXPECT().Ensure(mock.Anything).Return([]string{"b1"}, nil).Once()
			m.strategy.EXPECT().Maps(mock.Anything, "b1").Return(nil, failure).Once()
		}, failure},
		{"folders", func(m ucMocks) {
			m.builtin.EXPECT().Ensure(mock.Anything).Return([]string{"b1"}, nil).Once()
			m.strategy.EXPECT().Maps(mock.Anything, "b1").Return([]string{"kak-rabotat"}, nil).Once()
			m.folders.EXPECT().Loaded(mock.Anything, "b1").Return(nil, failure).Once()
		}, failure},
		{"the second project", func(m ucMocks) {
			m.builtin.EXPECT().Ensure(mock.Anything).Return([]string{"b1", "c1"}, nil).Once()
			m.strategy.EXPECT().Maps(mock.Anything, "b1").Return([]string{}, nil).Once()
			m.folders.EXPECT().Loaded(mock.Anything, "b1").Return([]string{}, nil).Once()
			m.strategy.EXPECT().Maps(mock.Anything, "c1").Return(nil, failure).Once()
		}, failure},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			tc.arrange(m)
			err := uc.LoadBuiltinProject(context.Background())
			if tc.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.want)
		})
	}
}

// Отказы загрузки карты встроенного проекта: разбор журнала, карты и комментариев, запись — в лог, карта не в базе.
func TestLoadBuiltinProject_MapRefused(t *testing.T) {
	t.Parallel()
	failure := errors.New("refused")
	files := []exchange.File{{Name: "docs/xpm/kak-rabotat/map.yaml", Data: []byte("xpm: 4\n")}}
	tests := []struct {
		name    string
		arrange func(t *testing.T, m ucMocks)
	}{
		{"journal", func(_ *testing.T, m ucMocks) {
			m.journals.EXPECT().PrepareJournal(mock.Anything, "b1", "kak-rabotat", []byte(nil)).Return(nil, failure).Once()
		}},
		{"map", func(t *testing.T, m ucMocks) {
			saved := 0
			m.journals.EXPECT().PrepareJournal(mock.Anything, "b1", "kak-rabotat", []byte(nil)).Return(saveIn(t, &saved), nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "b1", "kak-rabotat", []byte("xpm: 4\n")).Return(nil, failure).Once()
		}},
		{"comments", func(t *testing.T, m ucMocks) {
			saved := 0
			m.journals.EXPECT().PrepareJournal(mock.Anything, "b1", "kak-rabotat", []byte(nil)).Return(saveIn(t, &saved), nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "b1", "kak-rabotat", []byte("xpm: 4\n")).Return(saveIn(t, &saved), nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "b1", "kak-rabotat", []byte(nil)).Return(nil, failure).Once()
		}},
		{"record", func(t *testing.T, m ucMocks) {
			saved := 0
			m.journals.EXPECT().PrepareJournal(mock.Anything, "b1", "kak-rabotat", []byte(nil)).Return(saveIn(t, &saved), nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "b1", "kak-rabotat", []byte("xpm: 4\n")).Return(saveIn(t, &saved), nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "b1", "kak-rabotat", []byte(nil)).Return(saveIn(t, &saved), nil).Once()
			m.builtin.EXPECT().Record(mock.Anything, "b1", "kak-rabotat", files, mock.Anything).Return(failure).Once()
		}},
		{"journal save", func(t *testing.T, m ucMocks) {
			m.journals.EXPECT().PrepareJournal(mock.Anything, "b1", "kak-rabotat", []byte(nil)).
				Return(func(context.Context) error { return failure }, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "b1", "kak-rabotat", []byte("xpm: 4\n")).
				Return(func(context.Context) error { t.Error("the map is saved after the journal failed"); return nil }, nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "b1", "kak-rabotat", []byte(nil)).
				Return(func(context.Context) error { t.Error("the comments are saved after the journal failed"); return nil }, nil).Once()
		}},
		{"map save", func(t *testing.T, m ucMocks) {
			saved := 0
			m.journals.EXPECT().PrepareJournal(mock.Anything, "b1", "kak-rabotat", []byte(nil)).Return(saveIn(t, &saved), nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "b1", "kak-rabotat", []byte("xpm: 4\n")).
				Return(func(context.Context) error { return failure }, nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "b1", "kak-rabotat", []byte(nil)).
				Return(func(context.Context) error { t.Error("the comments are saved after the map failed"); return nil }, nil).Once()
		}},
		{"comments save", func(t *testing.T, m ucMocks) {
			saved := 0
			m.journals.EXPECT().PrepareJournal(mock.Anything, "b1", "kak-rabotat", []byte(nil)).Return(saveIn(t, &saved), nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "b1", "kak-rabotat", []byte("xpm: 4\n")).Return(saveIn(t, &saved), nil).Once()
			m.comments.EXPECT().PrepareComments(mock.Anything, "b1", "kak-rabotat", []byte(nil)).
				Return(func(context.Context) error { return failure }, nil).Once()
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := logtest.Capture()
			uc, m := newLoggedUC(t, rec)
			m.builtin.EXPECT().Ensure(mock.Anything).Return([]string{"b1"}, nil).Once()
			m.strategy.EXPECT().Maps(mock.Anything, "b1").Return([]string{"kak-rabotat"}, nil).Once()
			m.folders.EXPECT().Loaded(mock.Anything, "b1").Return([]string{}, nil).Once()
			m.strategy.EXPECT().Check(mock.Anything, "b1", "kak-rabotat").Return(nil, files, nil).Once()
			tc.arrange(t, m)

			require.NoError(t, uc.LoadBuiltinProject(context.Background()))
			failed, ok := rec.Find(slog.LevelWarn, "built-in map not loaded")
			require.True(t, ok)
			require.Equal(t, failure.Error(), failed.Str("error"))
			require.False(t, rec.Has(slog.LevelInfo, "built-in map loaded"))
		})
	}
}
