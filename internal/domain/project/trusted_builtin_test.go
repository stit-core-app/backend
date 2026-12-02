package project_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/project/mocks"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/pgtest"
)

const builtinRoot = "/data/projects/stit-core"

// errorPath — путь метода в TestTrusted_ErrorsAreDeclared: исходы порта по его контракту (nil — путь без порта) и вызов.
type errorPath struct {
	outcomes []error
	call     func(t *testing.T, outcome error) error
}

// guide — опись встроенного проекта: карта по умолчанию только для чтения, за ней две учебные.
var guide = project.BuiltinCatalog{
	Org: "stit-core", Name: "Учебный проект", Root: builtinRoot,
	Maps: []project.BuiltinMap{
		{Slug: "kak-rabotat", Access: project.AccessReadOnly, Default: true},
		{Slug: "zapis-k-vrachu", Access: project.AccessEditable},
		{Slug: "dozvon-v-kliniku", Access: project.AccessEditable},
	},
}

// newBuiltinTrusted — Trusted на строгих моках с описью c: Catalog отвечает c ровно catalogCalls раз.
func newBuiltinTrusted(t *testing.T, c project.BuiltinCatalog, catalogCalls int) (*project.Trusted, trustedMocks, *mocks.MockBuiltinMaps) {
	t.Helper()
	m := trustedMocks{mocks.NewMockProjectRepository(t), mocks.NewMockMapFolderRepository(t), mocks.NewMockStrategyFork(t)}
	builtin := mocks.NewMockBuiltinMaps(t)
	if catalogCalls > 0 {
		builtin.EXPECT().Catalog().Return(c).Times(catalogCalls)
	}
	tr := project.NewTrusted(project.TrustedDeps{Projects: m.projects, Folders: m.folders, Fork: m.fork, Builtin: builtin, Tx: pgtest.Identity{}})
	return tr, m, builtin
}

// builtinStored — встроенный проект в базе по пути strategy.
func builtinStored(strategy string) *project.Project {
	return &project.Project{
		ID: "b1", Org: "stit-core", Name: "Учебный проект", Strategy: strategy, State: project.StateActive,
		Origin: project.OriginBuiltin, Version: 1, CreatedAt: createdAt, UpdatedAt: createdAt,
	}
}

func builtinFolder(t *testing.T, slug string, access project.Access, reason string) *project.MapFolder {
	t.Helper()
	f, err := project.NewMapFolder("b1", slug, access, reason)
	require.NoError(t, err)
	return f
}

// Первый старт: проекта нет — файлы всех карт описи ложатся в его папку, проект заводится встроенным с путём папки.
func TestTrusted_EnsureBuiltinProject_FirstStart(t *testing.T) {
	t.Parallel()
	tr, m, builtin := newBuiltinTrusted(t, guide, 1)
	m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(nil, project.ErrNotFound).Once()
	placed := builtin.EXPECT().Place(mock.Anything, []string{"kak-rabotat", "zapis-k-vrachu", "dozvon-v-kliniku"}).Return(nil).Once()
	m.projects.EXPECT().Insert(mock.Anything, &project.Project{
		Org: "stit-core", Name: "Учебный проект", Strategy: builtinRoot, State: project.StateActive, Origin: project.OriginBuiltin,
	}).RunAndReturn(func(_ context.Context, p *project.Project) error {
		p.ID, p.Version, p.CreatedAt, p.UpdatedAt = "b1", 1, createdAt, createdAt
		return nil
	}).Once().NotBefore(placed)

	got, err := tr.EnsureBuiltinProject(context.Background())

	require.NoError(t, err)
	require.Equal(t, builtinStored(builtinRoot), got)
}

// Следующий старт: в папку ложатся только карты описи, которых нет в базе; проект и его путь — как есть.
func TestTrusted_EnsureBuiltinProject_NextStart(t *testing.T) {
	t.Parallel()
	tr, m, builtin := newBuiltinTrusted(t, guide, 1)
	m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(builtinStored(builtinRoot), nil).Once()
	m.folders.EXPECT().List(mock.Anything, "b1").Return([]*project.MapFolder{
		builtinFolder(t, "kak-rabotat", project.AccessReadOnly, "пример"), builtinFolder(t, "svoya", project.AccessEditable, ""),
	}, nil).Once()
	builtin.EXPECT().Place(mock.Anything, []string{"zapis-k-vrachu", "dozvon-v-kliniku"}).Return(nil).Once()

	got, err := tr.EnsureBuiltinProject(context.Background())

	require.NoError(t, err)
	require.Equal(t, builtinStored(builtinRoot), got)
}

// Папку данных приложения перенесли: путь проекта — новая папка, карты все в базе — класть нечего.
func TestTrusted_EnsureBuiltinProject_Moved(t *testing.T) {
	t.Parallel()
	tr, m, builtin := newBuiltinTrusted(t, guide, 1)
	m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(builtinStored("/old/projects/stit-core"), nil).Once()
	m.folders.EXPECT().List(mock.Anything, "b1").Return([]*project.MapFolder{
		builtinFolder(t, "dozvon-v-kliniku", project.AccessEditable, ""), builtinFolder(t, "kak-rabotat", project.AccessReadOnly, "пример"),
		builtinFolder(t, "zapis-k-vrachu", project.AccessEditable, ""),
	}, nil).Once()
	builtin.EXPECT().Place(mock.Anything, []string{}).Return(nil).Once()
	m.projects.EXPECT().UpdateStrategy(mock.Anything, builtinStored(builtinRoot)).RunAndReturn(func(_ context.Context, p *project.Project) error {
		p.Version = 2
		return nil
	}).Once()

	got, err := tr.EnsureBuiltinProject(context.Background())

	require.NoError(t, err)
	want := builtinStored(builtinRoot)
	want.Version = 2
	require.Equal(t, want, got)
}

// Встроенного проекта на устройстве нет — ничего не читается и не кладётся; организацию держит подключённый проект —
// отказ, файлы не кладутся.
func TestTrusted_EnsureBuiltinProject_None(t *testing.T) {
	t.Parallel()
	t.Run("no folder", func(t *testing.T) {
		t.Parallel()
		tr, _, _ := newBuiltinTrusted(t, project.BuiltinCatalog{Org: "stit-core", Name: "Учебный проект"}, 1)

		got, err := tr.EnsureBuiltinProject(context.Background())

		require.NoError(t, err)
		require.Nil(t, got)
	})
	t.Run("organization of a connected project", func(t *testing.T) {
		t.Parallel()
		tr, m, _ := newBuiltinTrusted(t, guide, 1)
		connected := stored("/projects/stit-core")
		connected.Org = "stit-core"
		m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(connected, nil).Once()

		got, err := tr.EnsureBuiltinProject(context.Background())

		require.ErrorIs(t, err, project.ErrBuiltInProject)
		require.Nil(t, got)
	})
}

// Новая папка карты встроенного проекта — с доступом по описи: карта по умолчанию только для чтения с причиной,
// учебная и карта вне описи правятся; загрузка — отпечатки и отметка; всё в транзакции.
func TestTrusted_RecordBuiltinMapFolder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		slug   string
		access project.Access
		reason string
	}{
		{"kak-rabotat", project.AccessReadOnly, "карта-пример приложения: её только читают"},
		{"zapis-k-vrachu", project.AccessEditable, ""},
		{"svoya", project.AccessEditable, ""},
	} {
		t.Run(tc.slug, func(t *testing.T) {
			t.Parallel()
			tr, m, _ := newBuiltinTrusted(t, guide, 1)
			files := disk(map[string]string{"map.yaml": "m1"})
			fresh := builtinFolder(t, tc.slug, tc.access, tc.reason)
			want := builtinFolder(t, tc.slug, tc.access, tc.reason)
			require.NoError(t, want.RecordLoaded(files, stamp))
			m.projects.EXPECT().GetByID(mock.Anything, "b1").Return(builtinStored(builtinRoot), nil).Once()
			m.folders.EXPECT().Insert(mock.MatchedBy(pgkit.InTx), fresh).Return(nil).Once()
			m.folders.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "b1", tc.slug).Return(builtinFolder(t, tc.slug, tc.access, tc.reason), nil).Once()
			m.folders.EXPECT().Update(mock.MatchedBy(pgkit.InTx), want).Return(nil).Once()

			got, err := tr.RecordBuiltinMapFolder(context.Background(), "b1", tc.slug, files, stamp)

			require.NoError(t, err)
			require.Equal(t, want, got)
		})
	}
	t.Run("not the built-in project", func(t *testing.T) {
		t.Parallel()
		tr, m, _ := newBuiltinTrusted(t, guide, 0)
		m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()

		_, err := tr.RecordBuiltinMapFolder(context.Background(), "p1", "kak-rabotat", disk(nil), stamp)

		require.ErrorIs(t, err, project.ErrNotFound)
	})
}

// Карта по умолчанию — папка карты описи с отметкой во встроенном проекте; нет папки данных, отметки, проекта или
// папки в базе, организация — подключённого проекта — её нет.
func TestTrusted_DefaultMap(t *testing.T) {
	t.Parallel()
	guideFolder := builtinFolder(t, "kak-rabotat", project.AccessReadOnly, "пример")
	t.Run("found", func(t *testing.T) {
		t.Parallel()
		tr, m, _ := newBuiltinTrusted(t, guide, 1)
		m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(builtinStored(builtinRoot), nil).Once()
		m.folders.EXPECT().List(mock.Anything, "b1").Return([]*project.MapFolder{builtinFolder(t, "dozvon-v-kliniku", project.AccessEditable, ""), guideFolder}, nil).Once()

		got, err := tr.DefaultMap(context.Background())

		require.NoError(t, err)
		require.Equal(t, &project.DefaultMap{Project: builtinStored(builtinRoot), Folder: guideFolder}, got)
	})
	noDefault := guide
	noDefault.Maps = guide.Maps[1:]
	noFolder := guide
	noFolder.Root = ""
	for _, tc := range []struct {
		name    string
		catalog project.BuiltinCatalog
		setup   func(m trustedMocks)
	}{
		{"no folder of the built-in project", noFolder, func(trustedMocks) {}},
		{"no default map in the manifest", noDefault, func(trustedMocks) {}},
		{"no built-in project in the base", guide, func(m trustedMocks) {
			m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(nil, project.ErrNotFound).Once()
		}},
		{"organization of a connected project", guide, func(m trustedMocks) {
			m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(stored(resolved), nil).Once()
		}},
		{"default map not loaded", guide, func(m trustedMocks) {
			m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(builtinStored(builtinRoot), nil).Once()
			m.folders.EXPECT().List(mock.Anything, "b1").Return([]*project.MapFolder{builtinFolder(t, "zapis-k-vrachu", project.AccessEditable, "")}, nil).Once()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tr, m, _ := newBuiltinTrusted(t, tc.catalog, 1)
			tc.setup(m)

			got, err := tr.DefaultMap(context.Background())

			require.NoError(t, err)
			require.Nil(t, got)
		})
	}
}

// Папки встроенного проекта — по порядку описи, карты вне описи — за ними, как отдала база.
func TestTrusted_ListMapFolders_Builtin(t *testing.T) {
	t.Parallel()
	tr, m, _ := newBuiltinTrusted(t, guide, 1)
	alpha, dozvon := builtinFolder(t, "alpha", project.AccessEditable, ""), builtinFolder(t, "dozvon-v-kliniku", project.AccessEditable, "")
	kak, svoya := builtinFolder(t, "kak-rabotat", project.AccessReadOnly, "пример"), builtinFolder(t, "svoya", project.AccessEditable, "")
	zapis := builtinFolder(t, "zapis-k-vrachu", project.AccessEditable, "")
	m.projects.EXPECT().GetByID(mock.Anything, "b1").Return(builtinStored(builtinRoot), nil).Once()
	m.folders.EXPECT().List(mock.Anything, "b1").Return([]*project.MapFolder{alpha, dozvon, kak, svoya, zapis}, nil).Once()

	got, err := tr.ListMapFolders(context.Background(), "b1")

	require.NoError(t, err)
	require.Equal(t, []*project.MapFolder{kak, zapis, dozvon, alpha, svoya}, got)
}

// builtinPaths — пути методов встроенного проекта для TestTrusted_ErrorsAreDeclared: исходы портов и ошибки описи.
func builtinPaths(infra error, forkErrs []error) map[string][]errorPath {
	ensure := func(t *testing.T, c project.BuiltinCatalog, setup func(m trustedMocks, b *mocks.MockBuiltinMaps)) error {
		tr, m, b := newBuiltinTrusted(t, c, 1)
		setup(m, b)
		_, err := tr.EnsureBuiltinProject(context.Background())
		return err
	}
	firstStart := func(m trustedMocks, b *mocks.MockBuiltinMaps) {
		m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(nil, project.ErrNotFound).Once()
		b.EXPECT().Place(mock.Anything, mock.Anything).Return(nil).Once()
	}
	invalid := func(change func(c *project.BuiltinCatalog)) func(t *testing.T, _ error) error {
		return func(t *testing.T, _ error) error {
			c := guide
			change(&c)
			return ensure(t, c, func(m trustedMocks, _ *mocks.MockBuiltinMaps) {
				m.projects.EXPECT().GetByOrg(mock.Anything, c.Org).Return(nil, project.ErrNotFound).Once()
			})
		}
	}
	record := func(t *testing.T, slug string, setup func(m trustedMocks)) error {
		tr, m, _ := newBuiltinTrusted(t, guide, 1)
		m.projects.EXPECT().GetByID(mock.Anything, "b1").Return(builtinStored(builtinRoot), nil).Once()
		setup(m)
		_, err := tr.RecordBuiltinMapFolder(context.Background(), "b1", slug, disk(nil), stamp)
		return err
	}
	return map[string][]errorPath{
		"EnsureBuiltinProject": {
			{[]error{infra}, func(t *testing.T, outcome error) error {
				return ensure(t, guide, func(m trustedMocks, _ *mocks.MockBuiltinMaps) {
					m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(nil, outcome).Once()
				})
			}},
			{nil, func(t *testing.T, _ error) error {
				return ensure(t, guide, func(m trustedMocks, _ *mocks.MockBuiltinMaps) {
					m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(stored(resolved), nil).Once()
				})
			}},
			{nil, invalid(func(c *project.BuiltinCatalog) { c.Org = "Stit Core" })},
			{nil, invalid(func(c *project.BuiltinCatalog) { c.Name = " " })},
			{nil, invalid(func(c *project.BuiltinCatalog) { c.Root = "data/projects/stit-core" })},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				return ensure(t, guide, func(m trustedMocks, _ *mocks.MockBuiltinMaps) {
					m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(builtinStored(builtinRoot), nil).Once()
					m.folders.EXPECT().List(mock.Anything, "b1").Return(nil, outcome).Once()
				})
			}},
			{append(forkErrs, project.ErrFilesChanged), func(t *testing.T, outcome error) error {
				return ensure(t, guide, func(m trustedMocks, b *mocks.MockBuiltinMaps) {
					m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(nil, project.ErrNotFound).Once()
					b.EXPECT().Place(mock.Anything, mock.Anything).Return(outcome).Once()
				})
			}},
			{[]error{infra, project.ErrConcurrentUpdate, project.ErrStrategyTaken}, func(t *testing.T, outcome error) error {
				return ensure(t, guide, func(m trustedMocks, b *mocks.MockBuiltinMaps) {
					firstStart(m, b)
					m.projects.EXPECT().Insert(mock.Anything, mock.Anything).Return(outcome).Once()
				})
			}},
			{[]error{infra, project.ErrConcurrentUpdate, project.ErrStrategyTaken}, func(t *testing.T, outcome error) error {
				return ensure(t, guide, func(m trustedMocks, b *mocks.MockBuiltinMaps) {
					m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(builtinStored("/old"), nil).Once()
					m.folders.EXPECT().List(mock.Anything, "b1").Return(nil, nil).Once()
					b.EXPECT().Place(mock.Anything, mock.Anything).Return(nil).Once()
					m.projects.EXPECT().UpdateStrategy(mock.Anything, mock.Anything).Return(outcome).Once()
				})
			}},
		},
		"RecordBuiltinMapFolder": {
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m, _ := newBuiltinTrusted(t, guide, 0)
				m.projects.EXPECT().GetByID(mock.Anything, "b1").Return(nil, outcome).Once()
				_, err := tr.RecordBuiltinMapFolder(context.Background(), "b1", "kak-rabotat", disk(nil), stamp)
				return err
			}},
			{nil, func(t *testing.T, _ error) error {
				tr, m, _ := newBuiltinTrusted(t, guide, 0)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				_, err := tr.RecordBuiltinMapFolder(context.Background(), "p1", "kak-rabotat", disk(nil), stamp)
				return err
			}},
			{nil, func(t *testing.T, _ error) error { return record(t, "Kak", func(trustedMocks) {}) }},
			{[]error{infra, project.ErrNotFound, project.ErrConcurrentUpdate}, func(t *testing.T, outcome error) error {
				return record(t, "kak-rabotat", func(m trustedMocks) {
					m.folders.EXPECT().Insert(mock.Anything, mock.Anything).Return(outcome).Once()
				})
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				return record(t, "kak-rabotat", func(m trustedMocks) {
					m.folders.EXPECT().Insert(mock.Anything, mock.Anything).Return(nil).Once()
					m.folders.EXPECT().GetForUpdate(mock.Anything, "b1", "kak-rabotat").Return(nil, outcome).Once()
				})
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				return record(t, "kak-rabotat", func(m trustedMocks) {
					m.folders.EXPECT().Insert(mock.Anything, mock.Anything).Return(nil).Once()
					m.folders.EXPECT().GetForUpdate(mock.Anything, "b1", "kak-rabotat").
						Return(builtinFolder(t, "kak-rabotat", project.AccessReadOnly, "пример"), nil).Once()
					m.folders.EXPECT().Update(mock.Anything, mock.Anything).Return(outcome).Once()
				})
			}},
		},
		"DefaultMap": {
			{[]error{infra}, func(t *testing.T, outcome error) error {
				tr, m, _ := newBuiltinTrusted(t, guide, 1)
				m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(nil, outcome).Once()
				_, err := tr.DefaultMap(context.Background())
				return err
			}},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				tr, m, _ := newBuiltinTrusted(t, guide, 1)
				m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(builtinStored(builtinRoot), nil).Once()
				m.folders.EXPECT().List(mock.Anything, "b1").Return(nil, outcome).Once()
				_, err := tr.DefaultMap(context.Background())
				return err
			}},
		},
	}
}

// Сбой Place встроенного проекта — отказ без записи проекта: следующий старт повторит.
func TestTrusted_EnsureBuiltinProject_PlaceFails(t *testing.T) {
	t.Parallel()
	tr, m, builtin := newBuiltinTrusted(t, guide, 1)
	failure := errors.New("disk full")
	m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(nil, project.ErrNotFound).Once()
	builtin.EXPECT().Place(mock.Anything, mock.Anything).Return(failure).Once()

	got, err := tr.EnsureBuiltinProject(context.Background())

	require.ErrorIs(t, err, failure)
	require.Nil(t, got)
}
