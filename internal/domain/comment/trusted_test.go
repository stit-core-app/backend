package comment_test

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/comment"
	"git.stit.tech/stit-core-app/backend/internal/domain/comment/mocks"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/pgtest"
)

// newTrusted — Trusted на строгих моках хранилища и разбора: вызов, которого тест не ждёт, — провал.
func newTrusted(t *testing.T) (*comment.Trusted, *mocks.MockThreadRepository, *mocks.MockThreadsCodec) {
	t.Helper()
	repo, codec := mocks.NewMockThreadRepository(t), mocks.NewMockThreadsCodec(t)
	return comment.NewTrusted(comment.TrustedDeps{Threads: repo, Codec: codec, Tx: pgtest.Identity{}}), repo, codec
}

// Ветки из файла разобраны и проверены без базы, по порядку файла; файла нет — веток нет.
func TestTrusted_PrepareThreads(t *testing.T) {
	t.Parallel()
	tr, _, codec := newTrusted(t)
	source := []byte("context: 1\n")
	codec.EXPECT().Parse(source).Return(comment.Document{MapRef: "xpm:map:clinic", Threads: []comment.Record{record(2)}}, nil).Once()

	got, err := tr.PrepareThreads(context.Background(), "p1", "clinic", source)

	require.NoError(t, err)
	want, err := comment.LoadThread("p1", "clinic", record(2))
	require.NoError(t, err)
	require.Equal(t, []*comment.Thread{want}, got)

	none, err := tr.PrepareThreads(context.Background(), "p1", "clinic", nil)
	require.NoError(t, err)
	require.Equal(t, []*comment.Thread{}, none)
}

// Ветки заменяют ветки карты в транзакции.
func TestTrusted_SaveThreads(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	threads := []*comment.Thread{{N: 1}}
	repo.EXPECT().Replace(mock.MatchedBy(pgkit.InTx), "p1", "clinic", threads).Return(nil).Once()

	require.NoError(t, tr.SaveThreads(context.Background(), "p1", "clinic", threads))
}

// Лист — ветки хранилища под отбором со счётчиками всей карты.
func TestTrusted_ListThreads(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	open, resolved := &comment.Thread{N: 2, Ref: "xpm:map:clinic", State: comment.StateOpen},
		&comment.Thread{N: 1, Ref: "xpm:point:clinic/1", State: comment.StateResolved}
	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return([]*comment.Thread{resolved, open}, nil).Once()

	got, err := tr.ListThreads(context.Background(), "p1", "clinic", comment.Selection{Ref: "xpm:map:clinic"})

	require.NoError(t, err)
	require.Equal(t, &comment.Listing{Open: 1, Resolved: 1, Threads: []*comment.Thread{open}}, got)
}

// На каждом исходе своих портов метод Trusted отдаёт ровно ошибки своей строки TrustedErrors и сбои инфраструктуры;
// каждая ошибка строки достижима.
func TestTrusted_ErrorsAreDeclared(t *testing.T) {
	t.Parallel()
	infra := errors.New("db down")
	paths := []struct {
		method   string
		outcomes []error
		call     func(t *testing.T, outcome error) error
	}{
		{"PrepareThreads", []error{comment.ErrInvalidThread, comment.ErrFormatVersionMismatch}, func(t *testing.T, outcome error) error {
			tr, _, codec := newTrusted(t)
			codec.EXPECT().Parse(mock.Anything).Return(comment.Document{}, outcome).Once()
			_, err := tr.PrepareThreads(context.Background(), "p1", "clinic", []byte{})
			return err
		}},
		{"PrepareThreads", []error{nil}, func(t *testing.T, _ error) error {
			tr, _, codec := newTrusted(t)
			codec.EXPECT().Parse(mock.Anything).Return(comment.Document{MapRef: "xpm:map:other"}, nil).Once()
			_, err := tr.PrepareThreads(context.Background(), "p1", "clinic", []byte{})
			return err
		}},
		{"SaveThreads", []error{infra, comment.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Replace(mock.Anything, "p1", "clinic", mock.Anything).Return(outcome).Once()
			return tr.SaveThreads(context.Background(), "p1", "clinic", nil)
		}},
		{"ListThreads", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.ListThreads(context.Background(), "p1", "clinic", comment.Selection{})
			return err
		}},
	}
	var methods []string
	for m := range reflect.TypeFor[*comment.Trusted]().Methods() {
		methods = append(methods, m.Name)
	}
	require.Equal(t, methods, slices.Sorted(maps.Keys(comment.TrustedErrors)), "every method of Trusted has its line in TrustedErrors")
	produced := map[string][]error{}
	for _, p := range paths {
		for _, outcome := range p.outcomes {
			err := p.call(t, outcome)
			require.Error(t, err)
			if errors.Is(err, infra) {
				continue
			}
			line := comment.TrustedErrors[p.method]
			i := slices.IndexFunc(line, func(e error) bool { return errors.Is(err, e) })
			require.NotEqual(t, -1, i, "%v is not in TrustedErrors[%s]", err, p.method)
			produced[p.method] = append(produced[p.method], line[i])
		}
	}
	for method, line := range comment.TrustedErrors {
		for _, listed := range line {
			require.Contains(t, produced[method], listed, "TrustedErrors[%s] lists %v, which the method never returns", method, listed)
		}
	}
}
