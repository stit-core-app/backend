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
	guideFolder = exchange.Folder{Slug: "kak-rabotat", Access: "read-only", ReadOnlyReason: "пример", Sync: "ok"}
	guideMap    = &exchange.DefaultMap{ProjectID: "b1", Org: "stit-core", Folder: guideFolder}
	guideHead   = map[string]exchange.MapHead{"kak-rabotat": {Name: "Как работать со stit-core", Status: "draft", Modality: "гибрид"}}
	guideCard   = exchange.MapCard{
		Summary:  exchange.MapSummary{Slug: "kak-rabotat", Name: "Как работать со stit-core", Status: "draft", Folder: guideFolder, Default: true},
		Modality: "гибрид",
	}
)

// В проекте, где карта по умолчанию не своя, она первой строкой первой страницы — ссылкой на встроенный проект: её
// сводка — из него; всего — свои карты и она.
func TestListMaps_DefaultLink(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}, clinicFolder}, nil).Once()
	m.builtin.EXPECT().Default(mock.Anything).Return(guideMap, nil).Once()
	m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{"atlas"}).
		Return(map[string]exchange.MapHead{"atlas": {Name: "Атлас", Status: "stable"}}, nil).Once()
	m.journal.EXPECT().Heads(mock.Anything, "p1", []string{"atlas"}).Return(map[string]exchange.JournalHead{"atlas": {}}, nil).Once()
	m.mapRead.EXPECT().Heads(mock.Anything, "b1", []string{"kak-rabotat"}).Return(guideHead, nil).Once()
	m.journal.EXPECT().Heads(mock.Anything, "b1", []string{"kak-rabotat"}).Return(map[string]exchange.JournalHead{"kak-rabotat": {}}, nil).Once()

	list, total, err := uc.ListMaps(identitytest.Admin("a1"), "p1", paging.Page{Number: 1, Size: 2})

	require.NoError(t, err)
	require.Equal(t, 3, total)
	link := guideCard
	link.Link = &exchange.Link{ProjectID: "b1", Org: "stit-core"}
	require.Equal(t, []exchange.MapCard{link, {Summary: exchange.MapSummary{Slug: "atlas", Name: "Атлас", Status: "stable", Folder: exchange.Folder{Slug: "atlas"}}}}, list)
}

// Вторая страница — свои карты со сдвигом на ссылку, встроенный проект не читается.
func TestListMaps_DefaultLinkNextPage(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}, clinicFolder}, nil).Once()
	m.builtin.EXPECT().Default(mock.Anything).Return(guideMap, nil).Once()
	m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).
		Return(map[string]exchange.MapHead{"clinic": {Name: "Запись к врачу", Status: "draft"}}, nil).Once()
	m.journal.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).Return(map[string]exchange.JournalHead{"clinic": {}}, nil).Once()

	list, total, err := uc.ListMaps(identitytest.Admin("a1"), "p1", paging.Page{Number: 2, Size: 2})

	require.NoError(t, err)
	require.Equal(t, 3, total)
	require.Equal(t, []exchange.MapCard{{Summary: exchange.MapSummary{Slug: "clinic", Name: "Запись к врачу", Status: "draft", Folder: clinicFolder}}}, list)
}

// Во встроенном проекте карта по умолчанию — своя: без ссылки, с отметкой, по порядку папок.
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

// Карту по умолчанию не прочесть или нет её сводки во встроенном проекте — отказ перечня.
func TestListMaps_DefaultRefused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	t.Run("default map", func(t *testing.T) {
		t.Parallel()
		uc, m := newUC(t)
		m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
		m.builtin.EXPECT().Default(mock.Anything).Return(nil, failure).Once()
		_, _, err := uc.ListMaps(identitytest.Admin("a1"), "p1", paging.Page{})
		require.ErrorIs(t, err, failure)
	})
	t.Run("own maps", func(t *testing.T) {
		t.Parallel()
		uc, m := newUC(t)
		m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
		m.builtin.EXPECT().Default(mock.Anything).Return(guideMap, nil).Once()
		m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{}).Return(nil, failure).Once()
		_, _, err := uc.ListMaps(identitytest.Admin("a1"), "p1", paging.Page{Size: 1})
		require.ErrorIs(t, err, failure)
	})
	t.Run("link", func(t *testing.T) {
		t.Parallel()
		uc, m := newUC(t)
		m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
		m.builtin.EXPECT().Default(mock.Anything).Return(guideMap, nil).Once()
		m.mapRead.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).Return(map[string]exchange.MapHead{"clinic": {}}, nil).Once()
		m.journal.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).Return(map[string]exchange.JournalHead{"clinic": {}}, nil).Once()
		m.mapRead.EXPECT().Heads(mock.Anything, "b1", []string{"kak-rabotat"}).Return(map[string]exchange.MapHead{}, nil).Once()
		m.journal.EXPECT().Heads(mock.Anything, "b1", []string{"kak-rabotat"}).Return(map[string]exchange.JournalHead{}, nil).Once()
		_, _, err := uc.ListMaps(identitytest.Admin("a1"), "p1", paging.Page{})
		require.ErrorIs(t, err, exchange.ErrMapNotFound)
	})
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

// Встроенный проект на старте: заведён, карты папки, которых нет в базе, загружены отметкой приложения — с проверкой
// утилитой и папкой встроенного проекта в одной транзакции; отказ карты — в лог, следующая грузится.
func TestLoadBuiltinProject(t *testing.T) {
	t.Parallel()
	rec := logtest.Capture()
	uc, m := newLoggedUC(t, rec)
	saved := 0
	files := []exchange.File{{Name: "docs/xpm/kak-rabotat/map.yaml", Data: []byte("xpm: 4\n")}}
	refused := errors.New("check failed")
	m.builtin.EXPECT().Ensure(mock.Anything).Return("b1", nil).Once()
	m.strategy.EXPECT().Maps(mock.Anything, "b1").Return([]string{"dozvon-v-kliniku", "kak-rabotat", "zapis-k-vrachu"}, nil).Once()
	m.folders.EXPECT().Loaded(mock.Anything, "b1").Return([]string{"zapis-k-vrachu"}, nil).Once()
	m.strategy.EXPECT().Check(mock.Anything, "b1", "dozvon-v-kliniku").Return(nil, nil, refused).Once()
	m.strategy.EXPECT().Check(mock.Anything, "b1", "kak-rabotat").Return(nil, files, nil).Once()
	notInTx := mock.MatchedBy(func(ctx context.Context) bool { return !pgkit.InTx(ctx) })
	m.journals.EXPECT().PrepareJournal(notInTx, "b1", "kak-rabotat", []byte(nil)).Return(saveIn(t, &saved), nil).Once()
	m.maps.EXPECT().PrepareMap(notInTx, "b1", "kak-rabotat", []byte("xpm: 4\n")).Return(saveIn(t, &saved), nil).Once()
	m.builtin.EXPECT().Record(mock.MatchedBy(pgkit.InTx), "b1", "kak-rabotat", files, exchange.Stamp{By: "приложение", At: now}).
		Return(nil).Once()

	require.NoError(t, uc.LoadBuiltinProject(context.Background()))

	require.Equal(t, 2, saved, "the journal and the map are written")
	failed, ok := rec.Find(slog.LevelWarn, "built-in map not loaded")
	require.True(t, ok)
	require.Equal(t, "dozvon-v-kliniku", failed.Str("map"))
	require.Equal(t, refused.Error(), failed.Str("error"))
	loaded, ok := rec.Find(slog.LevelInfo, "built-in map loaded")
	require.True(t, ok)
	require.Equal(t, "kak-rabotat", loaded.Str("map"))
}

// Встроенного проекта нет — ничего; не завести его, не прочесть перечень карт или папки — отказ джоба.
func TestLoadBuiltinProject_Stops(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	tests := []struct {
		name    string
		arrange func(m ucMocks)
		want    error
	}{
		{"no built-in project", func(m ucMocks) {
			m.builtin.EXPECT().Ensure(mock.Anything).Return("", nil).Once()
		}, nil},
		{"ensure", func(m ucMocks) {
			m.builtin.EXPECT().Ensure(mock.Anything).Return("", exchange.ErrStrategyUnavailable).Once()
		}, exchange.ErrStrategyUnavailable},
		{"maps", func(m ucMocks) {
			m.builtin.EXPECT().Ensure(mock.Anything).Return("b1", nil).Once()
			m.strategy.EXPECT().Maps(mock.Anything, "b1").Return(nil, failure).Once()
		}, failure},
		{"folders", func(m ucMocks) {
			m.builtin.EXPECT().Ensure(mock.Anything).Return("b1", nil).Once()
			m.strategy.EXPECT().Maps(mock.Anything, "b1").Return([]string{"kak-rabotat"}, nil).Once()
			m.folders.EXPECT().Loaded(mock.Anything, "b1").Return(nil, failure).Once()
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

// Отказы загрузки карты встроенного проекта: разбор журнала, разбор карты, запись — в лог, карта не в базе.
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
		{"record", func(t *testing.T, m ucMocks) {
			saved := 0
			m.journals.EXPECT().PrepareJournal(mock.Anything, "b1", "kak-rabotat", []byte(nil)).Return(saveIn(t, &saved), nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "b1", "kak-rabotat", []byte("xpm: 4\n")).Return(saveIn(t, &saved), nil).Once()
			m.builtin.EXPECT().Record(mock.Anything, "b1", "kak-rabotat", files, mock.Anything).Return(failure).Once()
		}},
		{"journal save", func(t *testing.T, m ucMocks) {
			m.journals.EXPECT().PrepareJournal(mock.Anything, "b1", "kak-rabotat", []byte(nil)).
				Return(func(context.Context) error { return failure }, nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "b1", "kak-rabotat", []byte("xpm: 4\n")).
				Return(func(context.Context) error { t.Error("the map is saved after the journal failed"); return nil }, nil).Once()
		}},
		{"map save", func(t *testing.T, m ucMocks) {
			saved := 0
			m.journals.EXPECT().PrepareJournal(mock.Anything, "b1", "kak-rabotat", []byte(nil)).Return(saveIn(t, &saved), nil).Once()
			m.maps.EXPECT().PrepareMap(mock.Anything, "b1", "kak-rabotat", []byte("xpm: 4\n")).
				Return(func(context.Context) error { return failure }, nil).Once()
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := logtest.Capture()
			uc, m := newLoggedUC(t, rec)
			m.builtin.EXPECT().Ensure(mock.Anything).Return("b1", nil).Once()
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
