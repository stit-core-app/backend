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

// Карта из файла сохраняется со снимком файла, именем, статусом и порядком списков.
func TestTrusted_RestoreMap(t *testing.T) {
	t.Parallel()
	tr, repo, codec := newTrusted(t)
	source := []byte("xpm: 4\n")
	want, err := xpm.NewMap("p1", "clinic", sample(), source)
	require.NoError(t, err)
	codec.EXPECT().Parse(source).Return(sample(), nil).Once()
	repo.EXPECT().Save(mock.Anything, want).RunAndReturn(func(_ context.Context, m *xpm.Map) error {
		m.ID = "m1"
		return nil
	}).Once()

	got, err := tr.RestoreMap(context.Background(), "p1", "clinic", source)

	require.NoError(t, err)
	want.ID = "m1"
	require.Equal(t, want, got)
}

// На каждом исходе своих портов RestoreMap отдаёт ровно ошибки своей строки TrustedErrors и сбои инфраструктуры;
// каждая ошибка строки достижима.
func TestTrusted_ErrorsAreDeclared(t *testing.T) {
	t.Parallel()
	infra := errors.New("db down")
	broken := sample()
	broken.Links[0].To = "9"
	paths := []struct {
		outcomes []error
		call     func(t *testing.T, outcome error) error
	}{
		{[]error{xpm.ErrInvalidMap, xpm.ErrFormatVersionMismatch}, func(t *testing.T, outcome error) error {
			tr, _, codec := newTrusted(t)
			codec.EXPECT().Parse(mock.Anything).Return(xpm.MapDocument{}, outcome).Once()
			_, err := tr.RestoreMap(context.Background(), "p1", "clinic", nil)
			return err
		}},
		{[]error{nil}, func(t *testing.T, _ error) error {
			tr, _, codec := newTrusted(t)
			codec.EXPECT().Parse(mock.Anything).Return(broken, nil).Once()
			_, err := tr.RestoreMap(context.Background(), "p1", "clinic", nil)
			return err
		}},
		{[]error{infra, xpm.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, codec := newTrusted(t)
			codec.EXPECT().Parse(mock.Anything).Return(sample(), nil).Once()
			repo.EXPECT().Save(mock.Anything, mock.Anything).Return(outcome).Once()
			_, err := tr.RestoreMap(context.Background(), "p1", "clinic", nil)
			return err
		}},
	}
	var methods []string
	for m := range reflect.TypeFor[*xpm.Trusted]().Methods() {
		methods = append(methods, m.Name)
	}
	require.Equal(t, methods, slices.Sorted(maps.Keys(xpm.TrustedErrors)), "every method of Trusted has its line in TrustedErrors")
	require.Equal(t, []error{xpm.ErrNotFound}, xpm.TrustedErrors["Map"])
	var produced []error
	for _, p := range paths {
		for _, outcome := range p.outcomes {
			err := p.call(t, outcome)
			require.Error(t, err)
			if errors.Is(err, infra) {
				continue
			}
			i := slices.IndexFunc(xpm.TrustedErrors["RestoreMap"], func(e error) bool { return errors.Is(err, e) })
			require.NotEqual(t, -1, i, "%v is not in TrustedErrors[RestoreMap]", err)
			produced = append(produced, xpm.TrustedErrors["RestoreMap"][i])
		}
	}
	for _, listed := range xpm.TrustedErrors["RestoreMap"] {
		require.Contains(t, produced, listed, "TrustedErrors[RestoreMap] lists %v, which the method never returns", listed)
	}
}

// Карта из базы — как есть; нет карты — ErrNotFound, сбой — как есть.
func TestTrusted_Map(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	want := &xpm.Map{ID: "m1", ProjectID: "p1", Slug: "clinic"}
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(want, nil).Once()

	got, err := tr.Map(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Same(t, want, got)
	for _, outcome := range []error{xpm.ErrNotFound, errors.New("db down")} {
		tr, repo, _ := newTrusted(t)
		repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
		_, err := tr.Map(context.Background(), "p1", "clinic")
		require.ErrorIs(t, err, outcome)
	}
}
