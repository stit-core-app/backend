package project_test

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/project/mocks"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/pgtest"
)

const (
	builtinRoot = "/data/projects/stit-core"
	clinicRoot  = "/data/projects/clinic"
)

// errorPath — путь метода в TestTrusted_ErrorsAreDeclared: исходы порта по его контракту (nil — путь без порта) и вызов.
type errorPath struct {
	outcomes []error
	call     func(t *testing.T, outcome error) error
}

// guide — опись: stit-core с картой по умолчанию, за ним клиника — с картой только для чтения среди правимых.
var guide = project.BuiltinCatalog{Projects: []project.BuiltinProject{
	{Org: "stit-core", Name: "stit-core", Root: builtinRoot, Maps: []project.BuiltinMap{
		{Slug: "kak-rabotat", Access: project.AccessEditable, Default: true},
	}},
	{Org: "clinic", Name: "Сеть клиник", Root: clinicRoot, Maps: []project.BuiltinMap{
		{Slug: "zapis-k-vrachu", Access: project.AccessEditable},
		{Slug: "dozvon-v-kliniku", Access: project.AccessReadOnly},
		{Slug: "zabor-biomateriala", Access: project.AccessEditable},
	}},
}}

// catalogOf — опись из проектов guide под номерами at: своя копия, её можно менять.
func catalogOf(at ...int) project.BuiltinCatalog {
	c := project.BuiltinCatalog{}
	for _, i := range at {
		c.Projects = append(c.Projects, guide.Projects[i])
	}
	return c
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

// builtinStored — встроенный проект stit-core в базе по пути strategy.
func builtinStored(strategy string) *project.Project {
	return &project.Project{
		ID: "b1", Org: "stit-core", Name: "stit-core", Strategy: strategy, State: project.StateActive,
		Origin: project.OriginBuiltin, Version: 1, CreatedAt: createdAt, UpdatedAt: createdAt,
	}
}

// clinicStored — встроенный проект клиники в базе.
func clinicStored() *project.Project {
	return &project.Project{
		ID: "c1", Org: "clinic", Name: "Сеть клиник", Strategy: clinicRoot, State: project.StateActive,
		Origin: project.OriginBuiltin, Version: 1, CreatedAt: createdAt, UpdatedAt: createdAt,
	}
}

func builtinFolder(t *testing.T, projectID, slug string, access project.Access, reason string) *project.MapFolder {
	t.Helper()
	f, err := project.NewMapFolder(projectID, slug, access, reason)
	require.NoError(t, err)
	return f
}

// inserted — проект, которому база проставила ID id, версию и время.
func inserted(id string) func(context.Context, *project.Project) error {
	return func(_ context.Context, p *project.Project) error {
		p.ID, p.Version, p.CreatedAt, p.UpdatedAt = id, 1, createdAt, createdAt
		return nil
	}
}

// Первый старт: проектов нет — файлы всех карт каждого проекта описи ложатся в его папку, проекты заводятся
// встроенными с путями своих папок по порядку описи.
func TestTrusted_EnsureBuiltinProjects_FirstStart(t *testing.T) {
	t.Parallel()
	tr, m, builtin := newBuiltinTrusted(t, guide, 1)
	m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(nil, project.ErrNotFound).Once()
	placed := builtin.EXPECT().Place(mock.Anything, "stit-core", []string{"kak-rabotat"}).Return(nil).Once()
	m.projects.EXPECT().Insert(mock.Anything, &project.Project{
		Org: "stit-core", Name: "stit-core", Strategy: builtinRoot, State: project.StateActive, Origin: project.OriginBuiltin,
	}).RunAndReturn(inserted("b1")).Once().NotBefore(placed)
	m.projects.EXPECT().GetByOrg(mock.Anything, "clinic").Return(nil, project.ErrNotFound).Once()
	clinic := builtin.EXPECT().Place(mock.Anything, "clinic", []string{"zapis-k-vrachu", "dozvon-v-kliniku", "zabor-biomateriala"}).
		Return(nil).Once()
	m.projects.EXPECT().Insert(mock.Anything, &project.Project{
		Org: "clinic", Name: "Сеть клиник", Strategy: clinicRoot, State: project.StateActive, Origin: project.OriginBuiltin,
	}).RunAndReturn(inserted("c1")).Once().NotBefore(clinic)

	got, err := tr.EnsureBuiltinProjects(context.Background())

	require.NoError(t, err)
	require.Equal(t, []*project.Project{builtinStored(builtinRoot), clinicStored()}, got)
}

// Следующий старт: в папку проекта ложатся только его карты описи, которых нет в базе; проекты и пути — как есть.
func TestTrusted_EnsureBuiltinProjects_NextStart(t *testing.T) {
	t.Parallel()
	tr, m, builtin := newBuiltinTrusted(t, guide, 1)
	m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(builtinStored(builtinRoot), nil).Once()
	m.folders.EXPECT().List(mock.Anything, "b1").Return([]*project.MapFolder{
		builtinFolder(t, "b1", "kak-rabotat", project.AccessEditable, ""), builtinFolder(t, "b1", "svoya", project.AccessEditable, ""),
	}, nil).Once()
	builtin.EXPECT().Place(mock.Anything, "stit-core", []string{}).Return(nil).Once()
	m.projects.EXPECT().GetByOrg(mock.Anything, "clinic").Return(clinicStored(), nil).Once()
	m.folders.EXPECT().List(mock.Anything, "c1").Return([]*project.MapFolder{
		builtinFolder(t, "c1", "zapis-k-vrachu", project.AccessEditable, ""),
	}, nil).Once()
	builtin.EXPECT().Place(mock.Anything, "clinic", []string{"dozvon-v-kliniku", "zabor-biomateriala"}).Return(nil).Once()

	got, err := tr.EnsureBuiltinProjects(context.Background())

	require.NoError(t, err)
	require.Equal(t, []*project.Project{builtinStored(builtinRoot), clinicStored()}, got)
}

// Описание встроенного проекта — из описи: новый проект заводится с ним, у заведённого новое описание описи пишется,
// путь остаётся.
func TestTrusted_EnsureBuiltinProjects_Description(t *testing.T) {
	t.Parallel()
	catalog := catalogOf(0)
	catalog.Projects[0].Description = "Путь проекта"
	described := func(text string) *project.Project {
		p := builtinStored(builtinRoot)
		p.Description = text
		return p
	}

	tr, m, builtin := newBuiltinTrusted(t, catalog, 1)
	m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(nil, project.ErrNotFound).Once()
	builtin.EXPECT().Place(mock.Anything, "stit-core", []string{"kak-rabotat"}).Return(nil).Once()
	m.projects.EXPECT().Insert(mock.Anything, &project.Project{
		Org: "stit-core", Name: "stit-core", Strategy: builtinRoot, Description: "Путь проекта", State: project.StateActive,
		Origin: project.OriginBuiltin,
	}).RunAndReturn(inserted("b1")).Once()
	got, err := tr.EnsureBuiltinProjects(context.Background())
	require.NoError(t, err)
	require.Equal(t, []*project.Project{described("Путь проекта")}, got)

	tr, m, builtin = newBuiltinTrusted(t, catalog, 1)
	m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(described("Старое"), nil).Once()
	m.folders.EXPECT().List(mock.Anything, "b1").Return([]*project.MapFolder{
		builtinFolder(t, "b1", "kak-rabotat", project.AccessEditable, ""),
	}, nil).Once()
	builtin.EXPECT().Place(mock.Anything, "stit-core", []string{}).Return(nil).Once()
	m.projects.EXPECT().Update(mock.Anything, described("Путь проекта")).Return(nil).Once()
	got, err = tr.EnsureBuiltinProjects(context.Background())
	require.NoError(t, err)
	require.Equal(t, []*project.Project{described("Путь проекта")}, got)
}

// Папку данных приложения перенесли: путь проекта — новая папка, карты все в базе — класть нечего.
func TestTrusted_EnsureBuiltinProjects_Moved(t *testing.T) {
	t.Parallel()
	tr, m, builtin := newBuiltinTrusted(t, catalogOf(0), 1)
	m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(builtinStored("/old/projects/stit-core"), nil).Once()
	m.folders.EXPECT().List(mock.Anything, "b1").Return([]*project.MapFolder{
		builtinFolder(t, "b1", "kak-rabotat", project.AccessEditable, ""),
	}, nil).Once()
	builtin.EXPECT().Place(mock.Anything, "stit-core", []string{}).Return(nil).Once()
	m.projects.EXPECT().Update(mock.Anything, builtinStored(builtinRoot)).RunAndReturn(func(_ context.Context, p *project.Project) error {
		p.Version = 2
		return nil
	}).Once()

	got, err := tr.EnsureBuiltinProjects(context.Background())

	require.NoError(t, err)
	want := builtinStored(builtinRoot)
	want.Version = 2
	require.Equal(t, []*project.Project{want}, got)
}

// Встроенных проектов на устройстве нет — ничего не читается и не кладётся; организацию держит подключённый проект —
// отказ, файлы не кладутся, следующий проект описи не заводится.
func TestTrusted_EnsureBuiltinProjects_None(t *testing.T) {
	t.Parallel()
	t.Run("no folder", func(t *testing.T) {
		t.Parallel()
		tr, _, _ := newBuiltinTrusted(t, project.BuiltinCatalog{}, 1)

		got, err := tr.EnsureBuiltinProjects(context.Background())

		require.NoError(t, err)
		require.Empty(t, got)
	})
	t.Run("organization of a connected project", func(t *testing.T) {
		t.Parallel()
		tr, m, _ := newBuiltinTrusted(t, guide, 1)
		connected := stored("/projects/stit-core")
		connected.Org = "stit-core"
		m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(connected, nil).Once()

		got, err := tr.EnsureBuiltinProjects(context.Background())

		require.ErrorIs(t, err, project.ErrBuiltInProject)
		require.Nil(t, got)
	})
}

// Сбой Place встроенного проекта — отказ без записи проекта: следующий старт повторит.
func TestTrusted_EnsureBuiltinProjects_PlaceFails(t *testing.T) {
	t.Parallel()
	tr, m, builtin := newBuiltinTrusted(t, guide, 1)
	failure := errors.New("disk full")
	m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(nil, project.ErrNotFound).Once()
	builtin.EXPECT().Place(mock.Anything, "stit-core", mock.Anything).Return(failure).Once()

	got, err := tr.EnsureBuiltinProjects(context.Background())

	require.ErrorIs(t, err, failure)
	require.Nil(t, got)
}

// Новая папка карты встроенного проекта — с доступом по описи своего проекта: карта только для чтения — с причиной,
// остальные карты описи и карта вне описи правятся, как и карта проекта, которого нет в описи; загрузка — отпечатки и
// отметка; всё в транзакции.
func TestTrusted_RecordBuiltinMapFolder(t *testing.T) {
	t.Parallel()
	gone := clinicStored()
	gone.ID, gone.Org = "g1", "gone"
	for _, tc := range []struct {
		name   string
		owner  *project.Project
		slug   string
		access project.Access
		reason string
	}{
		{"the default map", builtinStored(builtinRoot), "kak-rabotat", project.AccessEditable, ""},
		{"a read-only map", clinicStored(), "dozvon-v-kliniku", project.AccessReadOnly, "карта-пример приложения: её только читают"},
		{"another project of the manifest", builtinStored(builtinRoot), "dozvon-v-kliniku", project.AccessEditable, ""},
		{"a map outside the manifest", clinicStored(), "svoya", project.AccessEditable, ""},
		{"a project outside the manifest", gone, "dozvon-v-kliniku", project.AccessEditable, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tr, m, _ := newBuiltinTrusted(t, guide, 1)
			files := disk(map[string]string{"map.yaml": "m1"})
			fresh := builtinFolder(t, tc.owner.ID, tc.slug, tc.access, tc.reason)
			want := builtinFolder(t, tc.owner.ID, tc.slug, tc.access, tc.reason)
			require.NoError(t, want.RecordLoaded(files, stamp))
			m.projects.EXPECT().GetByID(mock.Anything, tc.owner.ID).Return(tc.owner, nil).Once()
			m.folders.EXPECT().Insert(mock.MatchedBy(pgkit.InTx), fresh).Return(nil).Once()
			m.folders.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), tc.owner.ID, tc.slug).
				Return(builtinFolder(t, tc.owner.ID, tc.slug, tc.access, tc.reason), nil).Once()
			m.folders.EXPECT().Update(mock.MatchedBy(pgkit.InTx), want).Return(nil).Once()

			got, err := tr.RecordBuiltinMapFolder(context.Background(), tc.owner.ID, tc.slug, files, stamp)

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

// Карта по умолчанию — папка карты описи с отметкой в её встроенном проекте, где бы он ни стоял в описи. Нет
// встроенных проектов или отметки в описи, проекта карты в базе, его организацию держит подключённый проект или папки
// карты нет в базе — её нет.
func TestTrusted_DefaultMap(t *testing.T) {
	t.Parallel()
	guideFolder := builtinFolder(t, "b1", "kak-rabotat", project.AccessEditable, "")
	tr, m, _ := newBuiltinTrusted(t, catalogOf(1, 0), 1)
	m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(builtinStored(builtinRoot), nil).Once()
	m.folders.EXPECT().List(mock.Anything, "b1").Return([]*project.MapFolder{builtinFolder(t, "b1", "alpha", project.AccessEditable, ""), guideFolder}, nil).Once()

	got, err := tr.DefaultMap(context.Background())

	require.NoError(t, err)
	require.Equal(t, &project.DefaultMap{Project: builtinStored(builtinRoot), Folder: guideFolder}, got)
	connected := stored(resolved)
	connected.Org = "stit-core"
	for _, tc := range []struct {
		name    string
		catalog project.BuiltinCatalog
		setup   func(m trustedMocks)
	}{
		{"no built-in projects", project.BuiltinCatalog{}, func(trustedMocks) {}},
		{"no default map in the manifest", catalogOf(1), func(trustedMocks) {}},
		{"the project of the map is not in the base", catalogOf(0, 1), func(m trustedMocks) {
			m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(nil, project.ErrNotFound).Once()
		}},
		{"organization of a connected project", catalogOf(0), func(m trustedMocks) {
			m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(connected, nil).Once()
		}},
		{"default map not loaded", catalogOf(0), func(m trustedMocks) {
			m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(builtinStored(builtinRoot), nil).Once()
			m.folders.EXPECT().List(mock.Anything, "b1").Return([]*project.MapFolder{}, nil).Once()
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

// Папки встроенного проекта — по порядку его описи, карты вне описи — за ними, как отдала база; у проекта, которого в
// описи нет, — как отдала база.
func TestTrusted_ListMapFolders_Builtin(t *testing.T) {
	t.Parallel()
	base := []string{"alpha", "dozvon-v-kliniku", "kak-rabotat", "zabor-biomateriala", "zapis-k-vrachu"}
	for _, tc := range []struct {
		name    string
		catalog project.BuiltinCatalog
		want    []string
	}{
		{"by the manifest", guide, []string{"zapis-k-vrachu", "dozvon-v-kliniku", "zabor-biomateriala", "alpha", "kak-rabotat"}},
		{"not in the manifest", catalogOf(0), base},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tr, m, _ := newBuiltinTrusted(t, tc.catalog, 1)
			folders := make([]*project.MapFolder, len(base))
			for i, slug := range base {
				folders[i] = builtinFolder(t, "c1", slug, project.AccessEditable, "")
			}
			m.projects.EXPECT().GetByID(mock.Anything, "c1").Return(clinicStored(), nil).Once()
			m.folders.EXPECT().List(mock.Anything, "c1").Return(folders, nil).Once()
			m.fork.EXPECT().WriteAccess(mock.Anything, clinicRoot, mock.Anything).Return(project.FilesWriteOpen).Times(len(base))

			got, err := tr.ListMapFolders(context.Background(), "c1")

			require.NoError(t, err)
			slugs := make([]string, len(got))
			for i, f := range got {
				slugs[i] = f.Slug
				require.Equal(t, project.FilesWriteOpen, f.FilesWrite, f.Slug)
			}
			require.Equal(t, tc.want, slugs)
		})
	}
}

// builtinPaths — пути методов встроенных проектов для TestTrusted_ErrorsAreDeclared: исходы портов и ошибки описи.
func builtinPaths(infra error, forkErrs []error) map[string][]errorPath {
	ensure := func(t *testing.T, c project.BuiltinCatalog, setup func(m trustedMocks, b *mocks.MockBuiltinMaps)) error {
		tr, m, b := newBuiltinTrusted(t, c, 1)
		setup(m, b)
		_, err := tr.EnsureBuiltinProjects(context.Background())
		return err
	}
	firstStart := func(m trustedMocks, b *mocks.MockBuiltinMaps) {
		m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(nil, project.ErrNotFound).Once()
		b.EXPECT().Place(mock.Anything, "stit-core", mock.Anything).Return(nil).Once()
	}
	invalid := func(change func(p *project.BuiltinProject)) func(t *testing.T, _ error) error {
		return func(t *testing.T, _ error) error {
			c := catalogOf(0)
			change(&c.Projects[0])
			return ensure(t, c, func(m trustedMocks, _ *mocks.MockBuiltinMaps) {
				m.projects.EXPECT().GetByOrg(mock.Anything, c.Projects[0].Org).Return(nil, project.ErrNotFound).Once()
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
	paths := map[string][]errorPath{
		"EnsureBuiltinProjects": {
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
			{nil, invalid(func(p *project.BuiltinProject) { p.Org = "Stit Core" })},
			{nil, invalid(func(p *project.BuiltinProject) { p.Name = " " })},
			{nil, invalid(func(p *project.BuiltinProject) { p.Root = "data/projects/stit-core" })},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				return ensure(t, guide, func(m trustedMocks, _ *mocks.MockBuiltinMaps) {
					m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(builtinStored(builtinRoot), nil).Once()
					m.folders.EXPECT().List(mock.Anything, "b1").Return(nil, outcome).Once()
				})
			}},
			{append(forkErrs, project.ErrFilesChanged), func(t *testing.T, outcome error) error {
				return ensure(t, guide, func(m trustedMocks, b *mocks.MockBuiltinMaps) {
					m.projects.EXPECT().GetByOrg(mock.Anything, "stit-core").Return(nil, project.ErrNotFound).Once()
					b.EXPECT().Place(mock.Anything, "stit-core", mock.Anything).Return(outcome).Once()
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
					b.EXPECT().Place(mock.Anything, "stit-core", mock.Anything).Return(nil).Once()
					m.projects.EXPECT().Update(mock.Anything, mock.Anything).Return(outcome).Once()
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
						Return(builtinFolder(t, "b1", "kak-rabotat", project.AccessEditable, ""), nil).Once()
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
	maps.Copy(paths, retirePaths(infra, forkErrs))
	return paths
}
