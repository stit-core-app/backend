package xpm_test

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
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
		{"SaveMap", []error{infra, xpm.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Save(mock.Anything, mock.Anything).Return(outcome).Once()
			return tr.SaveMap(context.Background(), &xpm.Map{})
		}},
		{"Heads", []error{infra, xpm.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).Return(nil, outcome).Once()
			_, err := tr.Heads(context.Background(), "p1", []string{"clinic"})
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
	for _, method := range []string{"PrepareMap", "SaveMap", "Heads"} {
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

// Имя и статус карт — из хранилища как есть.
func TestTrusted_Heads(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	heads := []*xpm.Map{{ProjectID: "p1", Slug: "clinic", Name: "Запись к врачу", Status: "draft"}}
	repo.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}).Return(heads, nil).Once()

	got, err := tr.Heads(context.Background(), "p1", []string{"clinic"})

	require.NoError(t, err)
	require.Equal(t, heads, got)
}
