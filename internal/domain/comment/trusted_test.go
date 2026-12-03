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
		{"ThreadsFile", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.ThreadsFile(context.Background(), "p1", "clinic")
			return err
		}},
		{"Recorded", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.Recorded(context.Background(), "p1", "clinic", key, "h1")
			return err
		}},
		{"Recorded", []error{comment.ErrRequestReused, comment.ErrThreadNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()
			repo.EXPECT().Request(mock.Anything, "p1", "clinic", key).Return(requestOf(outcome), nil).Once()
			_, err := tr.Recorded(context.Background(), "p1", "clinic", key, "h1")
			return err
		}},
		{"PostThread", []error{infra, comment.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()
			repo.EXPECT().Request(mock.Anything, "p1", "clinic", key).Return(nil, nil).Once()
			repo.EXPECT().Insert(mock.Anything, mock.Anything).Return(outcome).Once()
			_, err := tr.PostThread(context.Background(), postInput)
			return err
		}},
		{"PostThread", []error{comment.ErrInvalidPost}, func(t *testing.T, _ error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()
			repo.EXPECT().Request(mock.Anything, "p1", "clinic", key).Return(nil, nil).Once()
			in := postInput
			in.Post.Text = " "
			_, err := tr.PostThread(context.Background(), in)
			return err
		}},
		{"PostThread", []error{comment.ErrRequestReused, comment.ErrThreadNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()
			repo.EXPECT().Request(mock.Anything, "p1", "clinic", key).Return(requestOf(outcome), nil).Once()
			_, err := tr.PostThread(context.Background(), postInput)
			return err
		}},
		{"PostThread", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.PostThread(context.Background(), postInput)
			return err
		}},
		{"ReplyThread", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.ReplyThread(context.Background(), replyInput)
			return err
		}},
		{"ReplyThread", []error{comment.ErrRequestReused, comment.ErrThreadNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()
			repo.EXPECT().Request(mock.Anything, "p1", "clinic", key).Return(requestOf(outcome), nil).Once()
			_, err := tr.ReplyThread(context.Background(), replyInput)
			return err
		}},
		{"ReplyThread", []error{comment.ErrThreadNotFound, comment.ErrInvalidPost}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()
			repo.EXPECT().Request(mock.Anything, "p1", "clinic", key).Return(nil, nil).Once()
			in := replyInput
			if errors.Is(outcome, comment.ErrThreadNotFound) {
				in.N = 9
			} else {
				in.Post.By = ""
			}
			_, err := tr.ReplyThread(context.Background(), in)
			return err
		}},
		{"ReplyThread", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()
			repo.EXPECT().Request(mock.Anything, "p1", "clinic", key).Return(nil, nil).Once()
			repo.EXPECT().Update(mock.Anything, mock.Anything).Return(outcome).Once()
			_, err := tr.ReplyThread(context.Background(), replyInput)
			return err
		}},
		{"SetThreadState", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.SetThreadState(context.Background(), stateInput)
			return err
		}},
		{"SetThreadState", []error{
			comment.ErrThreadNotFound, comment.ErrAlreadyResolved, comment.ErrNotResolved, comment.ErrInvalidPost,
		}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()
			in := stateInput
			switch {
			case errors.Is(outcome, comment.ErrThreadNotFound):
				in.N = 9
			case errors.Is(outcome, comment.ErrAlreadyResolved):
				in.N = 1
			case errors.Is(outcome, comment.ErrNotResolved):
				in.State = comment.StateOpen
			default:
				in.State = "закрыт"
			}
			_, err := tr.SetThreadState(context.Background(), in)
			return err
		}},
		{"SetThreadState", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()
			repo.EXPECT().Update(mock.Anything, mock.Anything).Return(outcome).Once()
			_, err := tr.SetThreadState(context.Background(), stateInput)
			return err
		}},
		{"DeleteThread", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.DeleteThread(context.Background(), stateInput)
			return err
		}},
		{"DeleteThread", []error{comment.ErrThreadNotFound, comment.ErrInvalidPost}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()
			in := stateInput
			if errors.Is(outcome, comment.ErrThreadNotFound) {
				in.N = 4
			} else {
				in.Stamp.By = ""
			}
			_, err := tr.DeleteThread(context.Background(), in)
			return err
		}},
		{"DeleteThread", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()
			repo.EXPECT().Update(mock.Anything, mock.Anything).Return(outcome).Once()
			_, err := tr.DeleteThread(context.Background(), stateInput)
			return err
		}},
		{"RestoreThread", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.RestoreThread(context.Background(), "p1", "clinic", 4)
			return err
		}},
		{"RestoreThread", []error{comment.ErrRestoreUnavailable}, func(t *testing.T, _ error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()
			_, err := tr.RestoreThread(context.Background(), "p1", "clinic", 3)
			return err
		}},
		{"RestoreThread", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()
			repo.EXPECT().Update(mock.Anything, mock.Anything).Return(outcome).Once()
			_, err := tr.RestoreThread(context.Background(), "p1", "clinic", 4)
			return err
		}},
		{"ThreadsHead", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.ThreadsHead(context.Background(), "p1", "clinic")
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

// key — ключ запроса записи в кейсах.
const key = "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0b"

var (
	postInput = comment.PostInput{
		ProjectID: "p1", Slug: "clinic", Ref: "xpm:point:clinic/1", Field: "name",
		Post: comment.Post{By: "Аналитик", At: "2026-12-03T05:00:00Z", Text: "Кто звонит?"}, RequestID: key, Hash: "h1",
	}
	replyInput = comment.ReplyInput{
		ProjectID: "p1", Slug: "clinic", N: 2, Post: comment.Post{By: "агент", At: "2026-12-03T05:00:00Z", Text: "Колл-центр"},
		RequestID: key, Hash: "h2",
	}
	stateInput = comment.StateInput{
		ProjectID: "p1", Slug: "clinic", N: 2, State: comment.StateResolved, Stamp: comment.Stamp{By: "Аналитик", At: "2026-12-03T05:00:00Z"},
	}
)

// stored — ветки карты в базе: решённая 1, открытая 2 и удалённая 4 — по номеру, как их отдаёт хранилище.
func stored() []*comment.Thread {
	post := []comment.Post{{By: "агент", At: at, Text: "?"}}
	return []*comment.Thread{
		{ID: "t1", N: 1, Ref: "xpm:map:clinic", State: comment.StateResolved, Resolved: &comment.Stamp{By: "агент", At: at}, Posts: post, Version: 1},
		{ID: "t2", N: 2, Ref: "xpm:point:clinic/1", State: comment.StateOpen, Posts: post, Version: 3},
		{ID: "t4", N: 4, Ref: "xpm:point:clinic/1", State: comment.StateOpen, Posts: post, Version: 1, Deleted: &comment.Stamp{By: "агент", At: at}},
	}
}

// requestOf — ключ запроса, повтор которого даёт outcome: другой отпечаток — ErrRequestReused, ветка удалена —
// ErrThreadNotFound.
func requestOf(outcome error) *comment.Request {
	if errors.Is(outcome, comment.ErrRequestReused) {
		return &comment.Request{ThreadID: "t2", Hash: "другое"}
	}
	return &comment.Request{ThreadID: "t4", Hash: "h1"}
}

// Файл комментариев — живые ветки базы по номеру в виде писателя; веток в базе нет — nil, без записи файла.
func TestTrusted_ThreadsFile(t *testing.T) {
	t.Parallel()
	tr, repo, codec := newTrusted(t)
	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()
	codec.EXPECT().Format(comment.FileOf("clinic", stored())).Return([]byte("comments\n"), nil).Once()

	got, err := tr.ThreadsFile(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, []byte("comments\n"), got)
	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return([]*comment.Thread{}, nil).Once()
	none, err := tr.ThreadsFile(context.Background(), "p1", "clinic")
	require.NoError(t, err)
	require.Nil(t, none)
}

// Новая ветка — следующий номер после всех, и удалённой, в транзакции; ключ запроса запоминается при ней с первой
// записью. Повтор ключа с тем же телом — ветка, которую он начал, без записи; ключ без запроса не пишется.
func TestTrusted_PostThread(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	repo.EXPECT().List(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(stored(), nil).Once()
	repo.EXPECT().Request(mock.MatchedBy(pgkit.InTx), "p1", "clinic", key).Return(nil, nil).Once()
	repo.EXPECT().Insert(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(th *comment.Thread) bool {
		return th.N == 5 && th.Ref == "xpm:point:clinic/1" && th.Field == "name" && th.Posts[0] == postInput.Post
	})).Run(func(_ context.Context, th *comment.Thread) { th.ID = "t5" }).Return(nil).Once()
	repo.EXPECT().RecordRequest(mock.MatchedBy(pgkit.InTx), comment.Request{
		ThreadID: "t5", ProjectID: "p1", Slug: "clinic", RequestID: key, PostN: 1, Hash: "h1",
	}).Return(nil).Once()

	got, err := tr.PostThread(context.Background(), postInput)

	require.NoError(t, err)
	require.Equal(t, []any{"t5", 5, comment.StateOpen}, []any{got.ID, got.N, got.State})

	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()
	repo.EXPECT().Request(mock.Anything, "p1", "clinic", key).Return(&comment.Request{ThreadID: "t2", Hash: "h1"}, nil).Once()
	replayed, err := tr.PostThread(context.Background(), postInput)
	require.NoError(t, err)
	require.Equal(t, 2, replayed.N)

	unkeyed := postInput
	unkeyed.RequestID = ""
	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
	repo.EXPECT().Insert(mock.Anything, mock.Anything).Return(nil).Once()
	first, err := tr.PostThread(context.Background(), unkeyed)
	require.NoError(t, err)
	require.Equal(t, 1, first.N)
}

// Ответ — в конец ветки в транзакции, ключ — при ней с номером записи; повтор ключа — та же ветка без записи.
func TestTrusted_ReplyThread(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	repo.EXPECT().List(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(stored(), nil).Once()
	repo.EXPECT().Request(mock.MatchedBy(pgkit.InTx), "p1", "clinic", key).Return(nil, nil).Once()
	repo.EXPECT().Update(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(th *comment.Thread) bool {
		return th.ID == "t2" && len(th.Posts) == 2 && th.Posts[1] == replyInput.Post
	})).Return(nil).Once()
	repo.EXPECT().RecordRequest(mock.MatchedBy(pgkit.InTx), comment.Request{
		ThreadID: "t2", ProjectID: "p1", Slug: "clinic", RequestID: key, PostN: 2, Hash: "h2",
	}).Return(nil).Once()

	got, err := tr.ReplyThread(context.Background(), replyInput)

	require.NoError(t, err)
	require.Len(t, got.Posts, 2)

	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()
	repo.EXPECT().Request(mock.Anything, "p1", "clinic", key).Return(&comment.Request{ThreadID: "t2", Hash: "h2"}, nil).Once()
	replayed, err := tr.ReplyThread(context.Background(), replyInput)
	require.NoError(t, err)
	require.Len(t, replayed.Posts, 1)
}

// Новое состояние — в транзакции: решённая ветка с отметкой.
func TestTrusted_SetThreadState(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	repo.EXPECT().List(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(stored(), nil).Once()
	repo.EXPECT().Update(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(th *comment.Thread) bool {
		return th.ID == "t2" && th.State == comment.StateResolved && *th.Resolved == stateInput.Stamp
	})).Return(nil).Once()

	got, err := tr.SetThreadState(context.Background(), stateInput)

	require.NoError(t, err)
	require.Equal(t, comment.StateResolved, got.State)
}

// Повтор ключа до транзакции: ветка ключа в нынешнем виде; ключа нет — nil.
func TestTrusted_Recorded(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Twice()
	repo.EXPECT().Request(mock.Anything, "p1", "clinic", key).Return(&comment.Request{ThreadID: "t1", Hash: "h1"}, nil).Once()
	repo.EXPECT().Request(mock.Anything, "p1", "clinic", key).Return(nil, nil).Once()

	got, err := tr.Recorded(context.Background(), "p1", "clinic", key, "h1")
	require.NoError(t, err)
	require.Equal(t, "t1", got.ID)
	none, err := tr.Recorded(context.Background(), "p1", "clinic", key, "h1")
	require.NoError(t, err)
	require.Nil(t, none)
}

// Удаление — в транзакции: ветка с отметкой кто и когда остаётся в базе.
func TestTrusted_DeleteThread(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	repo.EXPECT().List(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(stored(), nil).Once()
	repo.EXPECT().Update(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(th *comment.Thread) bool {
		return th.ID == "t2" && th.Deleted != nil && *th.Deleted == stateInput.Stamp
	})).Return(nil).Once()

	got, err := tr.DeleteThread(context.Background(), stateInput)

	require.NoError(t, err)
	require.Equal(t, &stateInput.Stamp, got.Deleted)
}

// Возврат — в транзакции: удалённая ветка без отметки с тем же номером и записями; не удалённая — как есть, без записи.
func TestTrusted_RestoreThread(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	repo.EXPECT().List(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(stored(), nil).Twice()
	repo.EXPECT().Update(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(th *comment.Thread) bool {
		return th.ID == "t4" && th.Deleted == nil
	})).Return(nil).Once()

	got, err := tr.RestoreThread(context.Background(), "p1", "clinic", 4)

	require.NoError(t, err)
	require.Equal(t, []any{4, (*comment.Stamp)(nil), 1}, []any{got.N, got.Deleted, len(got.Posts)})
	same, err := tr.RestoreThread(context.Background(), "p1", "clinic", 2)
	require.NoError(t, err)
	require.Equal(t, "t2", same.ID)
}

// Сводка для опроса — по всем веткам карты в базе.
func TestTrusted_ThreadsHead(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(stored(), nil).Once()

	got, err := tr.ThreadsHead(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, comment.HeadOf(stored()), got)
	require.Equal(t, 1, got.Open)
}
