package project_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
)

const appLoader = "приложение"

// mapDisk — файлы карты slug по порядку MapFiles: файл слоя layer, подготовка prep (пусто — её нет), остальных нет.
func mapDisk(slug, layer, prep string) []project.MapFile {
	files := []project.MapFile{}
	for _, name := range project.MapFiles(slug) {
		files = append(files, project.MapFile{Name: name, Absent: true})
	}
	files[0] = project.MapFile{Name: files[0].Name, Data: []byte(layer)}
	if prep != "" {
		files[5] = project.MapFile{Name: files[5].Name, Data: []byte(prep)}
	}
	return files
}

// image — файлы карты slug в образе: файл слоя layer, его map.md и подготовка prep.
func image(slug, layer, prep string) []project.MapFile {
	return []project.MapFile{
		{Name: "docs/xpm/" + slug + "/map.yaml", Data: []byte(layer)},
		{Name: "docs/xpm/" + slug + "/map.md", Data: []byte("# " + slug + "\n")},
		{Name: ".claude/skills/entrypoint/state/xpm/" + slug + "/prep.yaml", Data: []byte(prep)},
	}
}

// appFolder — папка карты slug клиники, загруженная by из файлов files, с revision записями после загрузки.
func appFolder(slug, by string, revision int, files []project.MapFile) *project.MapFolder {
	return &project.MapFolder{
		ProjectID: "c1", Slug: slug, Access: project.AccessEditable, Files: project.Fingerprints(files), Revision: revision,
		WrittenRevision: revision, Loaded: &project.LoadStamp{By: by, At: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)},
		Sync: project.SyncOK,
	}
}

// Карты, которые пора взять из образа заново: не тронутые после загрузки приложением, а в описи их нет или их файлы в
// образе другие. Правленную, загруженную человеком, изменённую на диске и ту, чьих файлов не прочесть, не трогают.
func TestTrusted_StaleBuiltinMaps(t *testing.T) {
	t.Parallel()
	tr, m, b := newBuiltinTrusted(t, guide, 0)
	old := mapDisk("zapis-k-vrachu", "xpm: 4\n# три карты\n", "prep: 1\n")
	same := mapDisk("dozvon-v-kliniku", "xpm: 4\n# дозвон\n", "")
	gone := mapDisk("old-map", "xpm: 4\n", "")
	changed := mapDisk("changed", "xpm: 4\n# руками\n", "")
	m.projects.EXPECT().GetByID(mock.Anything, "c1").Return(clinicStored(), nil).Once()
	m.folders.EXPECT().List(mock.Anything, "c1").Return([]*project.MapFolder{
		appFolder("zapis-k-vrachu", appLoader, 0, old),
		appFolder("dozvon-v-kliniku", appLoader, 0, same),
		appFolder("zabor-biomateriala", appLoader, 2, mapDisk("zabor-biomateriala", "xpm: 4\n", "")),
		appFolder("old-map", appLoader, 0, gone),
		appFolder("by-hand", "Аналитик", 0, mapDisk("by-hand", "xpm: 4\n", "")),
		appFolder("changed", appLoader, 0, mapDisk("changed", "xpm: 4\n", "")),
		appFolder("unreadable", appLoader, 0, mapDisk("unreadable", "xpm: 4\n", "")),
	}, nil).Once()
	m.fork.EXPECT().ReadMap(mock.Anything, clinicRoot, "zapis-k-vrachu").Return(old, nil).Once()
	m.fork.EXPECT().ReadMap(mock.Anything, clinicRoot, "dozvon-v-kliniku").Return(same, nil).Once()
	m.fork.EXPECT().ReadMap(mock.Anything, clinicRoot, "zabor-biomateriala").Return(mapDisk("zabor-biomateriala", "xpm: 4\n", ""), nil).Once()
	m.fork.EXPECT().ReadMap(mock.Anything, clinicRoot, "old-map").Return(gone, nil).Once()
	m.fork.EXPECT().ReadMap(mock.Anything, clinicRoot, "by-hand").Return(mapDisk("by-hand", "xpm: 4\n", ""), nil).Once()
	m.fork.EXPECT().ReadMap(mock.Anything, clinicRoot, "changed").Return(changed, nil).Once()
	m.fork.EXPECT().ReadMap(mock.Anything, clinicRoot, "unreadable").Return(nil, project.ErrUnreadableMapFile).Once()
	b.EXPECT().Image("clinic", "zapis-k-vrachu").Return(image("zapis-k-vrachu", "xpm: 4\n# визит к врачу\n", "prep: 1\n")).Once()
	b.EXPECT().Image("clinic", "dozvon-v-kliniku").Return(image("dozvon-v-kliniku", "xpm: 4\n# дозвон\n", "")[:2]).Once()
	b.EXPECT().Image("clinic", "old-map").Return(nil).Once()

	slugs, err := tr.StaleBuiltinMaps(context.Background(), "c1", appLoader)

	require.NoError(t, err)
	require.Equal(t, []string{"zapis-k-vrachu", "old-map"}, slugs)
}

// У подключённого проекта карт из образа нет — пусто, папки не читаются.
func TestTrusted_StaleBuiltinMaps_Customer(t *testing.T) {
	t.Parallel()
	tr, m, _ := newBuiltinTrusted(t, guide, 0)
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()

	slugs, err := tr.StaleBuiltinMaps(context.Background(), "p1", appLoader)

	require.NoError(t, err)
	require.Empty(t, slugs)
}

// Под замком папки карта проверяется снова: её тронули после проверки — false.
func TestTrusted_BeginRetireBuiltinMap(t *testing.T) {
	t.Parallel()
	gone := mapDisk("old-map", "xpm: 4\n", "")
	for _, tc := range []struct {
		name     string
		revision int
		want     bool
	}{{"untouched", 0, true}, {"edited meanwhile", 1, false}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tr, m, b := newBuiltinTrusted(t, guide, 0)
			m.projects.EXPECT().GetByID(mock.Anything, "c1").Return(clinicStored(), nil).Once()
			m.folders.EXPECT().GetForUpdate(mock.Anything, "c1", "old-map").Return(appFolder("old-map", appLoader, tc.revision, gone), nil).Once()
			m.fork.EXPECT().ReadMap(mock.Anything, clinicRoot, "old-map").Return(gone, nil).Once()
			if tc.want {
				b.EXPECT().Image("clinic", "old-map").Return(nil).Once()
			}

			due, err := tr.BeginRetireBuiltinMap(context.Background(), "c1", "old-map", appLoader)

			require.NoError(t, err)
			require.Equal(t, tc.want, due)
		})
	}
}

// Папка уходит из базы, а файлы её папки — с диска по отпечаткам прочитанного: файлов, которых нет, запись не трогает.
func TestTrusted_RetireBuiltinMap(t *testing.T) {
	t.Parallel()
	tr, m, _ := newBuiltinTrusted(t, guide, 0)
	folder := []project.FolderFile{}
	for _, name := range project.FolderFiles("old-map") {
		folder = append(folder, project.FolderFile{MapFile: project.MapFile{Name: name, Absent: true}})
	}
	folder[0].MapFile = project.MapFile{Name: folder[0].Name, Data: []byte("xpm: 4\n")}
	folder[1].MapFile = project.MapFile{Name: folder[1].Name, Data: []byte("# old-map\n")}
	m.projects.EXPECT().GetByID(mock.Anything, "c1").Return(clinicStored(), nil).Once()
	m.fork.EXPECT().ReadFolder(mock.Anything, clinicRoot, "old-map").Return(folder, nil).Once()
	deleted := m.folders.EXPECT().Delete(mock.Anything, "c1", "old-map").Return(nil).Once()
	m.fork.EXPECT().Write(mock.Anything, clinicRoot, []project.MapFile{
		{Name: "docs/xpm/old-map/map.yaml", Absent: true}, {Name: "docs/xpm/old-map/map.md", Absent: true},
	}, project.Fingerprints([]project.MapFile{folder[0].MapFile, folder[1].MapFile})).Return(nil).Once().NotBefore(deleted)

	require.NoError(t, tr.RetireBuiltinMap(context.Background(), "c1", "old-map"))
}

// retirePaths — пути ухода карт встроенного проекта для TestTrusted_ErrorsAreDeclared.
func retirePaths(infra error, forkErrs []error) map[string][]errorPath {
	retire := func(t *testing.T, setup func(m trustedMocks)) error {
		tr, m, _ := newBuiltinTrusted(t, guide, 0)
		m.projects.EXPECT().GetByID(mock.Anything, "c1").Return(clinicStored(), nil).Once()
		setup(m)
		return tr.RetireBuiltinMap(context.Background(), "c1", "old-map")
	}
	present := []project.FolderFile{{MapFile: project.MapFile{Name: "docs/xpm/old-map/map.yaml", Data: []byte("xpm: 4\n")}}}
	begin := func(t *testing.T, projectID string, setup func(m trustedMocks)) error {
		tr, m, _ := newBuiltinTrusted(t, guide, 0)
		setup(m)
		_, err := tr.BeginRetireBuiltinMap(context.Background(), projectID, "old-map", appLoader)
		return err
	}
	return map[string][]errorPath{
		"StaleBuiltinMaps": {
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m, _ := newBuiltinTrusted(t, guide, 0)
				m.projects.EXPECT().GetByID(mock.Anything, "c1").Return(nil, outcome).Once()
				_, err := tr.StaleBuiltinMaps(context.Background(), "c1", appLoader)
				return err
			}},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				tr, m, _ := newBuiltinTrusted(t, guide, 0)
				m.projects.EXPECT().GetByID(mock.Anything, "c1").Return(clinicStored(), nil).Once()
				m.folders.EXPECT().List(mock.Anything, "c1").Return(nil, outcome).Once()
				_, err := tr.StaleBuiltinMaps(context.Background(), "c1", appLoader)
				return err
			}},
		},
		"BeginRetireBuiltinMap": {
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				return begin(t, "c1", func(m trustedMocks) {
					m.projects.EXPECT().GetByID(mock.Anything, "c1").Return(nil, outcome).Once()
				})
			}},
			{nil, func(t *testing.T, _ error) error {
				return begin(t, "p1", func(m trustedMocks) {
					m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				})
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				return begin(t, "c1", func(m trustedMocks) {
					m.projects.EXPECT().GetByID(mock.Anything, "c1").Return(clinicStored(), nil).Once()
					m.folders.EXPECT().GetForUpdate(mock.Anything, "c1", "old-map").Return(nil, outcome).Once()
				})
			}},
		},
		"RetireBuiltinMap": {
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m, _ := newBuiltinTrusted(t, guide, 0)
				m.projects.EXPECT().GetByID(mock.Anything, "c1").Return(nil, outcome).Once()
				return tr.RetireBuiltinMap(context.Background(), "c1", "old-map")
			}},
			{nil, func(t *testing.T, _ error) error {
				tr, m, _ := newBuiltinTrusted(t, guide, 0)
				m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(stored(resolved), nil).Once()
				return tr.RetireBuiltinMap(context.Background(), "p1", "old-map")
			}},
			{forkErrs, func(t *testing.T, outcome error) error {
				return retire(t, func(m trustedMocks) {
					m.fork.EXPECT().ReadFolder(mock.Anything, clinicRoot, "old-map").Return(nil, outcome).Once()
				})
			}},
			{[]error{infra, project.ErrNotFound}, func(t *testing.T, outcome error) error {
				return retire(t, func(m trustedMocks) {
					m.fork.EXPECT().ReadFolder(mock.Anything, clinicRoot, "old-map").Return(present, nil).Once()
					m.folders.EXPECT().Delete(mock.Anything, "c1", "old-map").Return(outcome).Once()
				})
			}},
			{append(forkErrs, project.ErrFilesChanged), func(t *testing.T, outcome error) error {
				return retire(t, func(m trustedMocks) {
					m.fork.EXPECT().ReadFolder(mock.Anything, clinicRoot, "old-map").Return(present, nil).Once()
					m.folders.EXPECT().Delete(mock.Anything, "c1", "old-map").Return(nil).Once()
					m.fork.EXPECT().Write(mock.Anything, clinicRoot, mock.Anything, mock.Anything).Return(outcome).Once()
				})
			}},
		},
	}
}
