package xpm_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/mapfile"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/mocks"
)

// newTrusted — Trusted на строгих моках хранилища и разбора: вызов, которого тест не ждёт, — провал.
func newTrusted(t *testing.T) (*xpm.Trusted, *mocks.MockMapRepository, *mocks.MockMapCodec) {
	t.Helper()
	repo, codec := mocks.NewMockMapRepository(t), mocks.NewMockMapCodec(t)
	return xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: codec}), repo, codec
}

// Карта из файла разобрана и проверена без базы: снимок файла, имя, статус и порядок списков.
func TestTrusted_PrepareMap(t *testing.T) {
	t.Parallel()
	tr, _, codec := newTrusted(t)
	source := []byte("xpm: 4\n")
	want, err := xpm.NewMap("p1", "clinic", sample(), source)
	require.NoError(t, err)
	codec.EXPECT().Parse(source).Return(sample(), nil).Once()

	got, err := tr.PrepareMap(context.Background(), "p1", "clinic", source)

	require.NoError(t, err)
	require.Equal(t, want, got)
}

// Карта ложится в базу хранилищем как есть.
func TestTrusted_SaveMap(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	m, err := xpm.NewMap("p1", "clinic", sample(), []byte("xpm: 4\n"))
	require.NoError(t, err)
	repo.EXPECT().Save(mock.Anything, m).Return(nil).Once()

	require.NoError(t, tr.SaveMap(context.Background(), m))
}

// На каждом исходе своих портов метод Trusted отдаёт ровно ошибки своей строки TrustedErrors и сбои инфраструктуры;
// каждая ошибка строки достижима.
func TestTrusted_ErrorsAreDeclared(t *testing.T) {
	t.Parallel()
	infra := errors.New("db down")
	broken := sample()
	broken.Links[0].To = "9"
	planned := []error{
		xpm.ErrInvalidEdit, xpm.ErrElementNotFound, xpm.ErrIDTaken, xpm.ErrNothingChanged, xpm.ErrMapStable,
		xpm.ErrLinkExists, xpm.ErrElementChanged,
	}
	edits := map[error]xpm.Edit{
		xpm.ErrInvalidEdit:     {Action: "rename"},
		xpm.ErrElementNotFound: {Action: xpm.ActionEdit, Ref: "xpm:point:clinic/9", Field: "name", Value: raw(`"a"`)},
		xpm.ErrIDTaken:         {Action: xpm.ActionAdd, Ref: "xpm:point:clinic/1", Value: raw(`{}`)},
		xpm.ErrNothingChanged:  {Action: xpm.ActionEdit, Ref: "xpm:point:clinic/1", Field: "name", Value: raw(`"a"`)},
		xpm.ErrMapStable:       {Action: xpm.ActionEdit, Ref: "xpm:map:clinic", Field: "name", Value: raw(`"b"`)},
		xpm.ErrLinkExists:      {Action: xpm.ActionConnect, Ref: "xpm:map:clinic", Value: raw(`{"from":"1","to":"2","type":"ток"}`)},
		xpm.ErrElementChanged: {Action: xpm.ActionUndo, Ref: "xpm:map:clinic", Value: raw(`3`), Undo: []xpm.Item{
			{Ref: "xpm:point:clinic/1", Field: "name", Op: xpm.OpChange, Before: raw(`"b"`), After: raw(`"c"`)},
		}},
	}
	paths := []struct {
		method   string
		outcomes []error
		call     func(t *testing.T, outcome error) error
	}{
		{"PrepareMap", []error{xpm.ErrInvalidMap, xpm.ErrFormatVersionMismatch}, func(t *testing.T, outcome error) error {
			tr, _, codec := newTrusted(t)
			codec.EXPECT().Parse(mock.Anything).Return(xpm.MapDocument{}, outcome).Once()
			_, err := tr.PrepareMap(context.Background(), "p1", "clinic", nil)
			return err
		}},
		{"PrepareMap", []error{nil}, func(t *testing.T, _ error) error {
			tr, _, codec := newTrusted(t)
			codec.EXPECT().Parse(mock.Anything).Return(broken, nil).Once()
			_, err := tr.PrepareMap(context.Background(), "p1", "clinic", nil)
			return err
		}},
		{"Refs", []error{infra, xpm.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.Refs(context.Background(), "p1", "clinic")
			return err
		}},
		{"Refs", []error{xpm.ErrInvalidMap}, func(t *testing.T, outcome error) error {
			tr, repo, codec := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{Source: []byte("[")}, nil).Once()
			codec.EXPECT().Elements([]byte("["), "clinic").Return(xpm.Elements{}, outcome).Once()
			_, err := tr.Refs(context.Background(), "p1", "clinic")
			return err
		}},
		{"SaveMap", []error{infra, xpm.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Save(mock.Anything, mock.Anything).Return(outcome).Once()
			return tr.SaveMap(context.Background(), &xpm.Map{})
		}},
		{"DeleteMap", []error{infra, xpm.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Delete(mock.Anything, "p1", "clinic").Return(outcome).Once()
			return tr.DeleteMap(context.Background(), "p1", "clinic")
		}},
		{"Heads", []error{infra, xpm.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).Return(nil, outcome).Once()
			_, err := tr.Heads(context.Background(), "p1", []string{"clinic"})
			return err
		}},
		{"Heads", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, codec := newTrusted(t)
			repo.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).Return([]*xpm.Map{{Slug: "clinic"}}, nil).Once()
			codec.EXPECT().Passport(mock.Anything).Return(xpm.Passport{}, outcome).Once()
			_, err := tr.Heads(context.Background(), "p1", []string{"clinic"})
			return err
		}},
		{"EditMap", []error{infra, xpm.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.EditMap(context.Background(), editInput(xpm.Edit{}))
			return err
		}},
		{"EditMap", []error{xpm.ErrInvalidMap}, func(t *testing.T, outcome error) error {
			tr, codec := editTrusted(t)
			codec.EXPECT().Elements(mock.Anything, "clinic").Return(xpm.Elements{}, outcome).Once()
			_, err := tr.EditMap(context.Background(), editInput(xpm.Edit{}))
			return err
		}},
		{"EditMap", planned, func(t *testing.T, outcome error) error {
			tr, codec := editTrusted(t)
			codec.EXPECT().Elements(mock.Anything, "clinic").Return(planElements(outcome), nil).Once()
			_, err := tr.EditMap(context.Background(), editInput(edits[outcome]))
			return err
		}},
		{"PlanView", []error{infra, xpm.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.PlanView(context.Background(), editInput(xpm.Edit{}))
			return err
		}},
		{"PlanView", []error{xpm.ErrInvalidMap}, func(t *testing.T, outcome error) error {
			tr, codec := editTrusted(t)
			codec.EXPECT().Elements(mock.Anything, "clinic").Return(xpm.Elements{}, outcome).Once()
			_, err := tr.PlanView(context.Background(), editInput(xpm.Edit{}))
			return err
		}},
		{"PlanView", planned, func(t *testing.T, outcome error) error {
			tr, codec := editTrusted(t)
			codec.EXPECT().Elements(mock.Anything, "clinic").Return(onePoint(), nil).Once()
			codec.EXPECT().Rebuild("clinic", mock.Anything).Return(xpm.Rebuilt{Elements: onePoint()}, nil).Once()
			codec.EXPECT().Rebuild("clinic", mock.Anything).Return(xpm.Rebuilt{Elements: planElements(outcome)}, nil).Once()
			_, err := tr.PlanView(context.Background(), editInput(edits[outcome]))
			return err
		}},
		{"Values", []error{infra, xpm.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.Values(context.Background(), "p1", "clinic", nil)
			return err
		}},
		{"Values", []error{xpm.ErrInvalidMap}, func(t *testing.T, outcome error) error {
			tr, codec := editTrusted(t)
			codec.EXPECT().Elements(mock.Anything, "clinic").Return(xpm.Elements{}, outcome).Once()
			_, err := tr.Values(context.Background(), "p1", "clinic", nil)
			return err
		}},
		{"EditMap", []error{xpm.ErrInvalidMap}, func(t *testing.T, outcome error) error {
			tr, codec := editTrusted(t)
			codec.EXPECT().Elements(mock.Anything, "clinic").Return(onePoint(), nil).Once()
			codec.EXPECT().Apply(mock.Anything, "clinic", mock.Anything).Return(nil, outcome).Once()
			_, err := tr.EditMap(context.Background(), editInput(rename()))
			return err
		}},
		{"EditMap", []error{xpm.ErrFormatVersionMismatch}, func(t *testing.T, outcome error) error {
			tr, codec := editTrusted(t)
			codec.EXPECT().Elements(mock.Anything, "clinic").Return(onePoint(), nil).Once()
			codec.EXPECT().Apply(mock.Anything, "clinic", mock.Anything).Return([]byte("xpm: 5\n"), nil).Once()
			codec.EXPECT().Parse([]byte("xpm: 5\n")).Return(xpm.MapDocument{}, outcome).Once()
			_, err := tr.EditMap(context.Background(), editInput(rename()))
			return err
		}},
		{"LoadDiff", []error{xpm.ErrInvalidMap, infra}, func(t *testing.T, outcome error) error {
			tr, _, codec := newTrusted(t)
			codec.EXPECT().Rebuild("clinic", mock.Anything).Return(xpm.Rebuilt{}, nil).Once()
			codec.EXPECT().Elements([]byte("xpm: 4\n"), "clinic").Return(xpm.Elements{}, outcome).Once()
			_, err := tr.LoadDiff(context.Background(), "clinic", nil, []byte("xpm: 4\n"), nil)
			return err
		}},
		{"EditMap", []error{nil}, func(t *testing.T, _ error) error {
			tr, codec := editTrusted(t)
			codec.EXPECT().Elements(mock.Anything, "clinic").Return(onePoint(), nil).Once()
			codec.EXPECT().Apply(mock.Anything, "clinic", mock.Anything).Return([]byte("xpm: 4\n"), nil).Once()
			codec.EXPECT().Parse([]byte("xpm: 4\n")).Return(broken, nil).Once()
			_, err := tr.EditMap(context.Background(), editInput(rename()))
			return err
		}},
		{"NewMap", []error{xpm.ErrInvalidMap}, func(t *testing.T, _ error) error {
			tr, _, _ := newTrusted(t)
			_, err := tr.NewMap(context.Background(), "p1", nil, xpm.NewMapInput{Name: "«!»", Modality: "как есть"})
			return err
		}},
		{"NewMap", []error{xpm.ErrInvalidMap, infra}, func(t *testing.T, outcome error) error {
			tr, _, codec := newTrusted(t)
			codec.EXPECT().New(mock.Anything, "potrebitel").Return(nil, outcome).Once()
			_, err := tr.NewMap(context.Background(), "p1", nil, xpm.NewMapInput{Name: "Отгрузка", Modality: "как есть"})
			return err
		}},
		{"NewMap", []error{infra}, func(t *testing.T, outcome error) error {
			tr, _, codec := newTrusted(t)
			codec.EXPECT().New(mock.Anything, "potrebitel").Return([]byte("xpm: 4\n"), nil).Once()
			codec.EXPECT().Parse([]byte("xpm: 4\n")).Return(xpm.MapDocument{}, outcome).Once()
			_, err := tr.NewMap(context.Background(), "p1", nil, xpm.NewMapInput{Name: "Отгрузка", Modality: "как есть"})
			return err
		}},
		{"NewMap", []error{infra}, func(t *testing.T, outcome error) error {
			tr, _, codec := newTrusted(t)
			codec.EXPECT().New(mock.Anything, "potrebitel").Return([]byte("xpm: 4\n"), nil).Once()
			codec.EXPECT().Parse([]byte("xpm: 4\n")).Return(sample(), nil).Once()
			codec.EXPECT().Elements([]byte("xpm: 4\n"), "otgruzka").Return(xpm.Elements{}, outcome).Once()
			_, err := tr.NewMap(context.Background(), "p1", nil, xpm.NewMapInput{Name: "Отгрузка", Modality: "как есть"})
			return err
		}},
	}
	var methods []string
	for m := range reflect.TypeFor[*xpm.Trusted]().Methods() {
		methods = append(methods, m.Name)
	}
	require.Equal(t, methods, slices.Sorted(maps.Keys(xpm.TrustedErrors)), "every method of Trusted has its line in TrustedErrors")
	require.Equal(t, []error{xpm.ErrNotFound}, xpm.TrustedErrors["Map"])
	produced := map[string][]error{}
	for _, p := range paths {
		for _, outcome := range p.outcomes {
			err := p.call(t, outcome)
			require.Error(t, err)
			if errors.Is(err, infra) {
				continue
			}
			line := xpm.TrustedErrors[p.method]
			i := slices.IndexFunc(line, func(e error) bool { return errors.Is(err, e) })
			require.NotEqual(t, -1, i, "%v is not in TrustedErrors[%s]", err, p.method)
			produced[p.method] = append(produced[p.method], line[i])
		}
	}
	for _, method := range []string{"PrepareMap", "SaveMap", "DeleteMap", "Heads", "EditMap", "LoadDiff", "PlanView", "Values", "NewMap"} {
		for _, listed := range xpm.TrustedErrors[method] {
			require.Contains(t, produced[method], listed, "TrustedErrors[%s] lists %v, which the method never returns", method, listed)
		}
	}
}

// Карта из базы — с деревом файла; нет карты — ErrNotFound, сбой — как есть.
func TestTrusted_Map(t *testing.T) {
	t.Parallel()
	tr, repo, codec := newTrusted(t)
	source := []byte("xpm: 4\n")
	want := &xpm.Map{ID: "m1", ProjectID: "p1", Slug: "clinic", Source: source}
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(want, nil).Once()
	codec.EXPECT().Tree(source).Return(map[string]any{"xpm": 4}, nil).Once()

	got, err := tr.Map(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Same(t, want, got)
	require.Equal(t, map[string]any{"xpm": 4}, got.Tree)
	for _, outcome := range []error{xpm.ErrNotFound, errors.New("db down")} {
		tr, repo, _ := newTrusted(t)
		repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
		_, err := tr.Map(context.Background(), "p1", "clinic")
		require.ErrorIs(t, err, outcome)
	}
}

// Файл в базе, который не читается деревом, — сбой, а не карта без дерева.
func TestTrusted_Map_TreeFails(t *testing.T) {
	t.Parallel()
	tr, repo, codec := newTrusted(t)
	failure := errors.New("map tree: broken")
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{Slug: "clinic", Source: []byte("{")}, nil).Once()
	codec.EXPECT().Tree([]byte("{")).Return(nil, failure).Once()

	got, err := tr.Map(context.Background(), "p1", "clinic")

	require.ErrorIs(t, err, failure)
	require.Nil(t, got)
}

// Имя и статус карт — из хранилища как есть, модальность и цель — из паспорта снимка каждой карты; цели нет — пусто.
func TestTrusted_Heads(t *testing.T) {
	t.Parallel()
	tr, repo, codec := newTrusted(t)
	clinic, atlas := []byte("xpm: 4\nmap: {modality: как есть}\n"), []byte("xpm: 4\nmap: {modality: гибрид}\n")
	repo.EXPECT().Heads(mock.Anything, "p1", []string{"atlas", "clinic"}).Return([]*xpm.Map{
		{ProjectID: "p1", Slug: "atlas", Name: "Атлас", Status: "stable", Source: atlas},
		{ProjectID: "p1", Slug: "clinic", Name: "Запись к врачу", Status: "draft", Source: clinic},
	}, nil).Once()
	codec.EXPECT().Passport(atlas).Return(xpm.Passport{Modality: "гибрид"}, nil).Once()
	codec.EXPECT().Passport(clinic).Return(xpm.Passport{Modality: "как есть", Purpose: "Найти потери записи"}, nil).Once()

	got, err := tr.Heads(context.Background(), "p1", []string{"atlas", "clinic"})

	require.NoError(t, err)
	require.Equal(t, []*xpm.Map{
		{ProjectID: "p1", Slug: "atlas", Name: "Атлас", Status: "stable", Modality: "гибрид", Source: atlas},
		{
			ProjectID: "p1", Slug: "clinic", Name: "Запись к врачу", Status: "draft", Modality: "как есть",
			Purpose: "Найти потери записи", Source: clinic,
		},
	}, got)
}

// Адреса элементов карты — из разбора снимка в базе, по порядку файла.
func TestTrusted_Refs(t *testing.T) {
	t.Parallel()
	tr, repo, codec := newTrusted(t)
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{Source: []byte("xpm: 4\n")}, nil).Once()
	codec.EXPECT().Elements([]byte("xpm: 4\n"), "clinic").
		Return(xpm.Elements{Refs: []string{"xpm:stage:clinic/a", "xpm:point:clinic/1"}}, nil).Once()

	refs, err := tr.Refs(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, []string{"xpm:stage:clinic/a", "xpm:point:clinic/1"}, refs)
}

// Поля вида — по схеме слоя из разбора карты.
func TestTrusted_Fields(t *testing.T) {
	t.Parallel()
	tr, _, codec := newTrusted(t)
	codec.EXPECT().Fields("lane").Return([]string{"id", "name"}).Once()

	require.Equal(t, []string{"id", "name"}, tr.Fields("lane"))
}

// editInput — правка карты clinic проекта p1 с журналом в одну правку.
func editInput(e xpm.Edit) xpm.EditMapInput {
	return xpm.EditMapInput{ProjectID: "p1", Slug: "clinic", Edit: e, Journal: []xpm.Item{{Ref: "xpm:map:clinic", Op: xpm.OpAdd}}}
}

// editTrusted — Trusted на строгих моках, карта clinic в базе — «xpm: 4».
func editTrusted(t *testing.T) (*xpm.Trusted, *mocks.MockMapCodec) {
	t.Helper()
	tr, repo, codec := newTrusted(t)
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{ProjectID: "p1", Slug: "clinic", Source: []byte("xpm: 4\n")}, nil).Once()
	return tr, codec
}

// planElements — карта из точки 1 и линии 1→2, на которой правка из edits даёт отказ outcome: устойчивая — у
// ErrMapStable.
func planElements(outcome error) xpm.Elements {
	status := "draft"
	if errors.Is(outcome, xpm.ErrMapStable) {
		status = "stable"
	}
	return els(nil, "xpm:map:clinic", `{"name":"x","status":"`+status+`","links":[{"from":"1","to":"2","type":"ток"}]}`,
		"xpm:point:clinic/1", `{"id":"1","type":"point","name":"a"}`)
}

func onePoint() xpm.Elements {
	return els([]string{"patient"}, "xpm:map:clinic", `{"name":"x","status":"draft"}`, "xpm:point:clinic/1", `{"id":"1","type":"point","name":"a"}`)
}

func rename() xpm.Edit {
	return xpm.Edit{Action: xpm.ActionEdit, Ref: "xpm:point:clinic/1", Field: "name", Value: raw(`"b"`)}
}

// Правка на настоящем разборе: элементы правки — по карте, карта после правки — разобранная и проверенная, перенос —
// вся карта, пока журнал её не объясняет, и пусто, когда объясняет.
func TestTrusted_EditMap(t *testing.T) {
	t.Parallel()
	src, cur := clinic(t)
	codec := mapfile.New()
	repo := mocks.NewMockMapRepository(t)
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{ID: "m1", ProjectID: "p1", Slug: "clinic", Source: src}, nil).Twice()
	tr := xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: codec})
	add := xpm.Edit{Action: xpm.ActionAdd, Ref: "xpm:point:clinic", Value: raw(`{"lane":"patient","name":"Звонок в клинику"}`)}

	got, err := tr.EditMap(context.Background(), xpm.EditMapInput{ProjectID: "p1", Slug: "clinic", Edit: add})

	require.NoError(t, err)
	require.Len(t, got.Pull, len(cur.Refs), "the journal explains nothing: the pull adds the whole map")
	for i, it := range got.Pull {
		require.Equal(t, xpm.Item{Ref: cur.Refs[i], Op: xpm.OpAdd, After: cur.Values[cur.Refs[i]]}, it)
	}
	require.Equal(t, []xpm.Item{{
		Ref: "xpm:point:clinic/18", Op: xpm.OpAdd, After: raw(`{"id":"18","type":"point","lane":"patient","name":"Звонок в клинику"}`),
	}}, got.Items)
	require.Equal(t, "Запись к врачу", got.Map.Name)
	require.Equal(t, "p1", got.Map.ProjectID)
	require.Contains(t, string(got.Map.Source), "  - id: \"18\"\n    type: point\n    lane: patient\n    name: Звонок в клинику\n")
	require.Equal(t, append(slices.Clone(cur.Refs[:len(cur.Refs)-3]), "xpm:point:clinic/18"), refsOf(t, got.Map.Source)[:len(cur.Refs)-2])

	again, err := tr.EditMap(context.Background(), xpm.EditMapInput{ProjectID: "p1", Slug: "clinic", Edit: add, Journal: got.Pull})
	require.NoError(t, err)
	require.Empty(t, again.Pull, "the journal with the pull explains the map")
	require.Equal(t, got.Items, again.Items)
}

// Удалить узел, на который ссылается зона, нельзя: разбор карты после правки называет, кто ссылается.
func TestTrusted_EditMap_BrokenReference(t *testing.T) {
	t.Parallel()
	src, _ := clinic(t)
	repo := mocks.NewMockMapRepository(t)
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{ProjectID: "p1", Slug: "clinic", Source: src}, nil).Once()
	tr := xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: mapfile.New()})

	_, err := tr.EditMap(context.Background(), xpm.EditMapInput{
		ProjectID: "p1", Slug: "clinic", Edit: xpm.Edit{Action: xpm.ActionRemove, Ref: "xpm:point:clinic/17"},
	})

	require.ErrorIs(t, err, xpm.ErrBrokenReference)
	require.ErrorContains(t, err, "zone z2: no node 17")
}

// Журнал, который не объясняет карту после правки, — ErrInvalidMap: такая правка разошлась бы с файлом правок; сбои
// сборки и разбора карты после правки — как есть.
func TestTrusted_EditMap_NotExplained(t *testing.T) {
	t.Parallel()
	failure := errors.New("map tree: broken")
	tests := []struct {
		name    string
		arrange func(codec *mocks.MockMapCodec)
		want    error
	}{
		{"the journal does not rebuild", func(codec *mocks.MockMapCodec) {
			codec.EXPECT().Rebuild("clinic", mock.Anything).Return(xpm.Rebuilt{}, failure).Once()
		}, failure},
		{"the edited map is not read", func(codec *mocks.MockMapCodec) {
			codec.EXPECT().Rebuild("clinic", mock.Anything).Return(xpm.Rebuilt{Elements: onePoint()}, nil).Once()
			codec.EXPECT().Elements([]byte("xpm: 4\n"), "clinic").Return(xpm.Elements{}, failure).Once()
		}, failure},
		{"the journal with the edit does not rebuild", func(codec *mocks.MockMapCodec) {
			codec.EXPECT().Rebuild("clinic", mock.Anything).Return(xpm.Rebuilt{Elements: onePoint()}, nil).Once()
			codec.EXPECT().Elements([]byte("xpm: 4\n"), "clinic").Return(onePoint(), nil).Once()
			codec.EXPECT().Rebuild("clinic", mock.Anything).Return(xpm.Rebuilt{}, failure).Once()
		}, failure},
		{"the journal does not explain the edit", func(codec *mocks.MockMapCodec) {
			renamed := els([]string{"patient"}, "xpm:map:clinic", `{"name":"x","status":"draft"}`, "xpm:point:clinic/1",
				`{"id":"1","type":"point","name":"b"}`)
			codec.EXPECT().Rebuild("clinic", mock.Anything).Return(xpm.Rebuilt{Elements: onePoint()}, nil).Once()
			codec.EXPECT().Elements([]byte("xpm: 4\n"), "clinic").Return(renamed, nil).Once()
			codec.EXPECT().Rebuild("clinic", mock.Anything).Return(xpm.Rebuilt{Elements: onePoint()}, nil).Once()
		}, xpm.ErrInvalidMap},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tr, codec := editTrusted(t)
			codec.EXPECT().Elements([]byte("xpm: 4\n"), "clinic").Return(onePoint(), nil).Once()
			codec.EXPECT().Apply([]byte("xpm: 4\n"), "clinic", []xpm.Item{{
				Ref: "xpm:point:clinic/1", Field: "name", Op: xpm.OpChange, Before: raw(`"a"`), After: raw(`"b"`),
			}}).Return([]byte("xpm: 4\n"), nil).Once()
			codec.EXPECT().Parse([]byte("xpm: 4\n")).Return(oneLane(), nil).Once()
			tc.arrange(codec)

			got, err := tr.EditMap(context.Background(), editInput(rename()))

			require.ErrorIs(t, err, tc.want)
			require.Nil(t, got)
		})
	}
}

// Отмена разбора на настоящем разборе: карта встаёт на собранную из действующих правок без разбора — элементы правки
// ставят её значения; переноса нет, журнал объяснял карту. Ставить нечего — ErrNothingChanged: отмена — след.
func TestTrusted_EditMap_Restore(t *testing.T) {
	t.Parallel()
	src, cur := clinic(t)
	repo := mocks.NewMockMapRepository(t)
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{ProjectID: "p1", Slug: "clinic", Source: src}, nil).Twice()
	tr := xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: mapfile.New()})
	journal := xpm.Transfer("clinic", xpm.Elements{Values: map[string]json.RawMessage{}}, cur)
	ref := cur.Refs[slices.IndexFunc(cur.Refs, func(r string) bool { return strings.HasPrefix(r, "xpm:point:clinic/") })]
	renamed := slices.Concat(journal, []xpm.Item{{Ref: ref, Field: "name", Op: xpm.OpChange, Before: raw(`"до"`), After: raw(`"До разбора"`)}})
	undo := func(restore []xpm.Item) xpm.EditMapInput {
		return xpm.EditMapInput{ProjectID: "p1", Slug: "clinic", Journal: journal, Edit: xpm.Edit{
			Action: xpm.ActionUndo, Ref: "xpm:map:clinic", Value: raw(`5`), Restore: restore,
		}}
	}

	got, err := tr.EditMap(context.Background(), undo(renamed))

	require.NoError(t, err)
	require.Empty(t, got.Pull, "the journal explained the map")
	var was struct{ Name json.RawMessage }
	require.NoError(t, json.Unmarshal(cur.Values[ref], &was))
	require.Equal(t, []xpm.Item{{Ref: ref, Field: "name", Op: xpm.OpChange, Before: was.Name, After: raw(`"До разбора"`)}}, got.Items)
	require.Contains(t, string(got.Map.Source), "name: До разбора\n")
	_, err = tr.EditMap(context.Background(), undo(journal))
	require.ErrorIs(t, err, xpm.ErrNothingChanged)
}

// Отмена разбора не собирается: сбой сборки журнала или правок без разбора — как есть; устойчивую карту не правят и
// отменой, а след на ней — тот же след: карту он не меняет.
func TestTrusted_EditMap_RestoreFails(t *testing.T) {
	t.Parallel()
	failure := errors.New("map tree: broken")
	journal := []xpm.Item{{Ref: "xpm:map:clinic", Op: xpm.OpAdd}}
	restore := []xpm.Item{{Ref: "xpm:point:clinic/1", Op: xpm.OpRemove}}
	stable := planElements(xpm.ErrMapStable)
	tests := []struct {
		name    string
		cur     xpm.Elements
		arrange func(codec *mocks.MockMapCodec)
		want    error
	}{
		{"the journal does not rebuild", onePoint(), func(codec *mocks.MockMapCodec) {
			codec.EXPECT().Rebuild("clinic", journal).Return(xpm.Rebuilt{}, failure).Once()
		}, failure},
		{"the restore does not rebuild", onePoint(), func(codec *mocks.MockMapCodec) {
			codec.EXPECT().Rebuild("clinic", journal).Return(xpm.Rebuilt{Elements: onePoint()}, nil).Once()
			codec.EXPECT().Rebuild("clinic", restore).Return(xpm.Rebuilt{}, failure).Once()
		}, failure},
		{"the map is stable", stable, func(codec *mocks.MockMapCodec) {
			codec.EXPECT().Rebuild("clinic", journal).Return(xpm.Rebuilt{Elements: stable}, nil).Once()
			codec.EXPECT().Rebuild("clinic", restore).Return(xpm.Rebuilt{Elements: onePoint()}, nil).Once()
		}, xpm.ErrMapStable},
		{"a trace on a stable map", stable, func(codec *mocks.MockMapCodec) {
			codec.EXPECT().Rebuild("clinic", journal).Return(xpm.Rebuilt{Elements: stable}, nil).Once()
			codec.EXPECT().Rebuild("clinic", restore).Return(xpm.Rebuilt{Elements: stable}, nil).Once()
		}, xpm.ErrNothingChanged},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tr, codec := editTrusted(t)
			codec.EXPECT().Elements([]byte("xpm: 4\n"), "clinic").Return(tc.cur, nil).Once()
			tc.arrange(codec)

			got, err := tr.EditMap(context.Background(), xpm.EditMapInput{
				ProjectID: "p1", Slug: "clinic", Journal: journal, Edit: xpm.Edit{Action: xpm.ActionUndo, Ref: "xpm:map:clinic", Restore: restore},
			})

			require.ErrorIs(t, err, tc.want)
			require.Nil(t, got)
		})
	}
}

func oneLane() xpm.MapDocument {
	return xpm.MapDocument{Name: "x", Status: "draft", Lanes: []xpm.Lane{{ID: "patient"}}}
}

// refsOf — адреса элементов карты по порядку файла.
func refsOf(t *testing.T, source []byte) []string {
	t.Helper()
	got, err := mapfile.New().Elements(source, "clinic")
	require.NoError(t, err)
	return got.Refs
}

// Загрузка на настоящем разборе: перенос — от карты по журналу файлов к файлу, потери — удаления элементов и полей
// карты базы, которых в файле нет, а не её изменения.
func TestTrusted_LoadDiff(t *testing.T) {
	t.Parallel()
	tr := xpm.NewTrusted(xpm.TrustedDeps{Maps: mocks.NewMockMapRepository(t), Codec: mapfile.New()})
	base := []byte("xpm: 4\nmap: {name: Карта, status: draft}\nlanes:\n  - {id: patient, name: Пациент, note: заметка}\n" +
		"  - {id: lab, name: Лаборатория}\n")
	file := []byte("xpm: 4\nmap: {name: Карта, status: draft}\nlanes:\n  - {id: patient, name: Пациент сети}\n")
	journal := []xpm.Item{
		{Ref: "xpm:map:clinic", Op: xpm.OpAdd, After: raw(`{"name":"Карта","status":"draft"}`)},
		{Ref: "xpm:lane:clinic/patient", Op: xpm.OpAdd, After: raw(`{"id":"patient","name":"Пациент сети"}`)},
	}

	got, err := tr.LoadDiff(context.Background(), "clinic", base, file, journal)

	require.NoError(t, err)
	require.Empty(t, got.Transfer, "the journal of the files explains their map")
	require.Equal(t, []xpm.Item{
		{Ref: "xpm:lane:clinic/lab", Op: xpm.OpRemove, Before: raw(`{"id":"lab","name":"Лаборатория"}`)},
		{Ref: "xpm:lane:clinic/patient", Field: "note", Op: xpm.OpRemove, Before: raw(`"заметка"`)},
	}, got.Losses)
	got, err = tr.LoadDiff(context.Background(), "clinic", base, file, journal[:1])
	require.NoError(t, err)
	require.Equal(t, []xpm.Item{{Ref: "xpm:lane:clinic/patient", Op: xpm.OpAdd, After: raw(`{"id":"patient","name":"Пациент сети"}`)}}, got.Transfer)
}

// Журнал файлов не собирается или карта базы не читается — отказ как есть.
func TestTrusted_LoadDiff_Fails(t *testing.T) {
	t.Parallel()
	failure := errors.New("codec down")
	for _, base := range []bool{false, true} {
		tr, _, codec := newTrusted(t)
		if base {
			codec.EXPECT().Rebuild("clinic", mock.Anything).Return(xpm.Rebuilt{}, nil).Once()
			codec.EXPECT().Elements([]byte("xpm: 4\n"), "clinic").Return(xpm.Elements{}, nil).Once()
			codec.EXPECT().Elements([]byte("xpm: 4\n# база\n"), "clinic").Return(xpm.Elements{}, failure).Once()
		} else {
			codec.EXPECT().Rebuild("clinic", mock.Anything).Return(xpm.Rebuilt{}, failure).Once()
		}

		got, err := tr.LoadDiff(context.Background(), "clinic", []byte("xpm: 4\n# база\n"), []byte("xpm: 4\n"), nil)

		require.ErrorIs(t, err, failure)
		require.Nil(t, got)
	}
}

// Правка на виде автора — на настоящем разборе: до у её элементов — с карты, какой её видел автор, а не с карты сейчас;
// перенос — разница журнала и карты в базе, его автор видел; карту в базе PlanView не меняет.
func TestTrusted_PlanView(t *testing.T) {
	t.Parallel()
	src, cur := clinic(t)
	codec := mapfile.New()
	full := make([]xpm.Item, 0, len(cur.Refs))
	for _, ref := range cur.Refs {
		full = append(full, xpm.Item{Ref: ref, Op: xpm.OpAdd, After: cur.Values[ref]})
	}
	renamed := xpm.Item{Ref: "xpm:point:clinic/1", Field: "name", Op: xpm.OpChange, Before: raw(`"Хочу к врачу!"`), After: raw(`"Записаться"`)}
	later, err := codec.Apply(src, "clinic", []xpm.Item{renamed})
	require.NoError(t, err)
	repo := mocks.NewMockMapRepository(t)
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{ProjectID: "p1", Slug: "clinic", Source: later}, nil).Twice()
	tr := xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: codec})
	edit := xpm.Edit{Action: xpm.ActionEdit, Ref: "xpm:point:clinic/1", Field: "name", Value: raw(`"Записаться к врачу"`)}

	got, err := tr.PlanView(context.Background(), xpm.EditMapInput{
		ProjectID: "p1", Slug: "clinic", Edit: edit, Journal: append(slices.Clone(full), renamed), View: full,
	})

	require.NoError(t, err)
	require.Empty(t, got.Pull, "the journal explains the map")
	require.Equal(t, []xpm.Item{{
		Ref: "xpm:point:clinic/1", Field: "name", Op: xpm.OpChange, Before: raw(`"Хочу к врачу!"`), After: raw(`"Записаться к врачу"`),
	}}, got.Items, "the author saw the name before the rename")
	require.Nil(t, got.Map, "the map in the base stays")
	pulled, err := tr.PlanView(context.Background(), xpm.EditMapInput{ProjectID: "p1", Slug: "clinic", Edit: edit, Journal: full, View: full})
	require.NoError(t, err)
	require.Equal(t, []xpm.Item{renamed}, pulled.Pull, "the files renamed the point after the journal")
	require.Equal(t, raw(`"Записаться"`), pulled.Items[0].Before, "the author saw the load of the files")
}

// Журнал или вид автора не собираются — отказ как есть.
func TestTrusted_PlanView_Fails(t *testing.T) {
	t.Parallel()
	failure := errors.New("map tree: broken")
	for _, view := range []bool{false, true} {
		tr, codec := editTrusted(t)
		codec.EXPECT().Elements([]byte("xpm: 4\n"), "clinic").Return(onePoint(), nil).Once()
		if view {
			codec.EXPECT().Rebuild("clinic", mock.Anything).Return(xpm.Rebuilt{Elements: onePoint()}, nil).Once()
		}
		codec.EXPECT().Rebuild("clinic", mock.Anything).Return(xpm.Rebuilt{}, failure).Once()

		got, err := tr.PlanView(context.Background(), editInput(rename()))

		require.ErrorIs(t, err, failure)
		require.Nil(t, got)
	}
}

// Значения мест на настоящем разборе: поле, элемент целиком, сосед дорожки слева; места нет — nil.
func TestTrusted_Values(t *testing.T) {
	t.Parallel()
	src, cur := clinic(t)
	repo := mocks.NewMockMapRepository(t)
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&xpm.Map{ProjectID: "p1", Slug: "clinic", Source: src}, nil).Once()
	tr := xpm.NewTrusted(xpm.TrustedDeps{Maps: repo, Codec: mapfile.New()})

	got, err := tr.Values(context.Background(), "p1", "clinic", []xpm.Item{
		{Ref: "xpm:point:clinic/17", Field: "name", Op: xpm.OpChange, Before: raw(`"а"`), After: raw(`"б"`)},
		{Ref: "xpm:point:clinic/17", Op: xpm.OpRemove, Before: raw(`{}`)},
		{Ref: "xpm:lane:clinic/lab", Op: xpm.OpMove, Before: raw(`"admin"`), After: raw(`"patient"`)},
		{Ref: "xpm:point:clinic/17", Field: "note", Op: xpm.OpAdd, After: raw(`"а"`)},
		{Ref: "xpm:point:clinic/99", Op: xpm.OpAdd, After: raw(`{}`)},
		{Ref: "xpm:lane:clinic/nurse", Op: xpm.OpMove, Before: raw(`"admin"`), After: raw(`"patient"`)},
	})

	require.NoError(t, err)
	require.Equal(t, []json.RawMessage{
		raw(`"Рекомендации на руках"`), cur.Values["xpm:point:clinic/17"], raw(`"doctor"`), nil, nil, nil,
	}, got)
}

// Адрес новой карты — по правилу xpm.py new: транслит в kebab-case до 48 знаков по границе слова, занятый — с суффиксом
// -2, -3; из названия без букв и цифр адреса нет.
func TestNewSlug(t *testing.T) {
	t.Parallel()
	require.Equal(t, "zapis-k-vrachu", xpm.NewSlug("Запись к врачу", []string{"atlas"}))
	require.Equal(t, "zapis-k-vrachu-2", xpm.NewSlug("Запись к врачу", []string{"zapis-k-vrachu"}))
	require.Equal(t, "zapis-k-vrachu-3", xpm.NewSlug("Запись к врачу", []string{"zapis-k-vrachu", "zapis-k-vrachu-2"}))
	require.Equal(t, "ochen-dlinnoe-nazvanie-protsessa-zapisi",
		xpm.NewSlug("Очень длинное название процесса записи пациента к врачу через сайт", nil))
	require.Equal(t, "elka-i-shchuka-2026", xpm.NewSlug("Ёлка и «щука» 2026", nil))
	require.Empty(t, xpm.NewSlug("«!»", nil))
}

// Новая карта: адрес мимо занятых, первая дорожка — «Потребитель», когда окно её не назвало, id дорожки — латиницей;
// элементы первой правки — карта целиком, добавлением с пустой карты; карта — разобранная из нового файла.
func TestTrusted_NewMap(t *testing.T) {
	t.Parallel()
	tr, _, codec := newTrusted(t)
	source := []byte("xpm: 4\n")
	in := xpm.NewMapInput{Name: "Запись к врачу", Modality: "как есть", Actor: " ", Purpose: "Найти потери"}
	defaulted := in
	defaulted.Actor = "Потребитель"
	codec.EXPECT().New(defaulted, "potrebitel").Return(source, nil).Once()
	codec.EXPECT().Parse(source).Return(sample(), nil).Once()
	codec.EXPECT().Elements(source, "zapis-k-vrachu-2").Return(xpm.Elements{
		Refs: []string{"xpm:map:zapis-k-vrachu-2", "xpm:lane:zapis-k-vrachu-2/potrebitel"},
		Values: map[string]json.RawMessage{
			"xpm:map:zapis-k-vrachu-2":             json.RawMessage(`{"name":"Запись к врачу"}`),
			"xpm:lane:zapis-k-vrachu-2/potrebitel": json.RawMessage(`{"id":"potrebitel"}`),
		},
	}, nil).Once()
	want, err := xpm.NewMap("p1", "zapis-k-vrachu-2", sample(), source)
	require.NoError(t, err)

	got, err := tr.NewMap(context.Background(), "p1", []string{"zapis-k-vrachu"}, in)

	require.NoError(t, err)
	require.Equal(t, &xpm.Created{Slug: "zapis-k-vrachu-2", Map: want, Items: []xpm.Item{
		{Ref: "xpm:map:zapis-k-vrachu-2", Op: xpm.OpAdd, After: json.RawMessage(`{"name":"Запись к врачу"}`)},
		{Ref: "xpm:lane:zapis-k-vrachu-2/potrebitel", Op: xpm.OpAdd, After: json.RawMessage(`{"id":"potrebitel"}`)},
	}}, got)
}

// Карта встроенного проекта уходит из базы ключом проекта и карты.
func TestTrusted_DeleteMap(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	repo.EXPECT().Delete(mock.Anything, "p1", "clinic").Return(nil).Once()

	require.NoError(t, tr.DeleteMap(context.Background(), "p1", "clinic"))
}
