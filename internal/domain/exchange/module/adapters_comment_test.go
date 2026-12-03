package module

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/comment"
	commentmocks "git.stit.tech/stit-core-app/backend/internal/domain/comment/mocks"
	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/pgtest"
)

// newCommentsPorts — адаптер веток поверх настоящего comment.Trusted на строгих моках хранилища и разбора.
func newCommentsPorts(t *testing.T) (*commentsAdapter, *commentmocks.MockThreadRepository, *commentmocks.MockThreadsCodec) {
	t.Helper()
	repo, codec := commentmocks.NewMockThreadRepository(t), commentmocks.NewMockThreadsCodec(t)
	return newCommentsAdapter(comment.NewTrusted(comment.TrustedDeps{Threads: repo, Codec: codec, Tx: pgtest.Identity{}})), repo, codec
}

var firstPost = comment.Post{By: "агент", At: "2026-11-29T14:05:00+03:00", Text: "Кто звонит?"}

// Ветки из файла: разбор — сразу, без базы; запись — возвращённой Save в транзакции вызывающего.
func TestCommentsAdapter_PrepareComments(t *testing.T) {
	t.Parallel()
	a, repo, codec := newCommentsPorts(t)
	record := comment.Record{N: 2, Ref: "xpm:map:clinic", State: comment.StateOpen, Posts: []comment.Post{firstPost}}
	codec.EXPECT().Parse([]byte("comments\n")).Return(comment.Document{MapRef: "xpm:map:clinic", Threads: []comment.Record{record}}, nil).Once()
	want, err := comment.LoadThread("p1", "clinic", record)
	require.NoError(t, err)

	save, err := a.PrepareComments(context.Background(), "p1", "clinic", []byte("comments\n"))

	require.NoError(t, err)
	ctx := pgkit.WithTestTx(context.Background())
	repo.EXPECT().Replace(mock.MatchedBy(pgkit.InTx), "p1", "clinic", []*comment.Thread{want}).Return(nil).Once()
	require.NoError(t, save(ctx))
}

// Каждая ошибка PrepareThreads и SaveThreads — свой sentinel exchange: файл не по схеме — файлы карты не по схеме, другой
// формат — другой формат, нет проекта — нет проекта; сбой — как есть.
func TestCommentsAdapter_Errors(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	translated := map[error]error{
		comment.ErrInvalidThread: exchange.ErrInvalidMapFiles, comment.ErrFormatVersionMismatch: exchange.ErrFormatVersionMismatch,
		comment.ErrNotFound: exchange.ErrNotFound,
	}
	for _, outcome := range append(slices.Clone(comment.TrustedErrors["PrepareThreads"]), failure) {
		a, _, codec := newCommentsPorts(t)
		codec.EXPECT().Parse(mock.Anything).Return(comment.Document{}, outcome).Once()
		_, err := a.PrepareComments(context.Background(), "p1", "clinic", []byte{})
		want, ok := translated[outcome]
		if !ok {
			want = failure
		}
		require.ErrorIs(t, err, want)
		if ok {
			require.NotErrorIs(t, err, outcome, "%v reaches exchange", outcome)
		}
	}
	for _, outcome := range append(slices.Clone(comment.TrustedErrors["SaveThreads"]), failure) {
		a, repo, _ := newCommentsPorts(t)
		save, err := a.PrepareComments(context.Background(), "p1", "clinic", nil)
		require.NoError(t, err)
		repo.EXPECT().Replace(mock.Anything, "p1", "clinic", []*comment.Thread{}).Return(outcome).Once()
		err = save(context.Background())
		want, ok := translated[outcome]
		if !ok {
			want = failure
		}
		require.ErrorIs(t, err, want)
		if ok {
			require.NotErrorIs(t, err, outcome, "%v reaches exchange", outcome)
		}
	}
	a, repo, _ := newCommentsPorts(t)
	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, failure).Twice()
	_, err := a.Comments(context.Background(), "p1", "clinic", exchange.CommentFilter{})
	require.ErrorIs(t, err, failure)
	_, err = a.Head(context.Background(), "p1", "clinic")
	require.ErrorIs(t, err, failure)
}

// Ветки под отбором — поля comment как есть в типах exchange, счётчики — вся карта; у открытой ветки отметки нет.
func TestCommentsAdapter_Comments(t *testing.T) {
	t.Parallel()
	a, repo, _ := newCommentsPorts(t)
	stamp := comment.Stamp{By: "Аналитик", At: "2026-11-29T15:00:00+03:00"}
	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return([]*comment.Thread{
		{N: 1, Ref: "xpm:point:clinic/1", Field: "name", State: comment.StateResolved, Resolved: &stamp, Posts: []comment.Post{firstPost}},
		{N: 2, Ref: "xpm:point:clinic/1", State: comment.StateOpen, Posts: []comment.Post{firstPost}},
		{N: 3, Ref: "xpm:map:clinic", State: comment.StateOpen, Posts: []comment.Post{firstPost}},
	}, nil).Once()

	got, err := a.Comments(context.Background(), "p1", "clinic", exchange.CommentFilter{Ref: "xpm:point:clinic/1"})

	require.NoError(t, err)
	want := exchange.CommentPost{By: firstPost.By, At: firstPost.At, Text: firstPost.Text}
	require.Equal(t, &exchange.MapComments{Open: 2, Resolved: 1, Threads: []exchange.CommentThread{
		{N: 2, Ref: "xpm:point:clinic/1", State: "открыт", Posts: []exchange.CommentPost{want}},
		{
			N: 1, Ref: "xpm:point:clinic/1", Field: "name", State: "решён", Posts: []exchange.CommentPost{want},
			Resolved: &exchange.CommentStamp{By: "Аналитик", At: "2026-11-29T15:00:00+03:00"},
		},
	}}, got)
}

// Записи веток: поля exchange — в comment как есть, подпись и время — у записи, у решения — отметка; ответ — ветка в
// типах exchange; файл — из базы; ключа нет — nil.
func TestCommentsAdapter_Writes(t *testing.T) {
	t.Parallel()
	a, repo, codec := newCommentsPorts(t)
	at := "2026-12-03T05:00:00Z"
	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return([]*comment.Thread{}, nil).Once()
	repo.EXPECT().Request(mock.Anything, "p1", "clinic", requestKey).Return(nil, nil).Times(3)
	repo.EXPECT().Insert(mock.Anything, mock.MatchedBy(func(th *comment.Thread) bool {
		return th.N == 1 && th.Ref == "xpm:point:clinic/1" && th.Field == "name" && th.Posts[0] == comment.Post{By: "Аналитик", At: at, Text: "Кто?"}
	})).Run(func(_ context.Context, th *comment.Thread) { th.ID = "t1" }).Return(nil).Once()
	repo.EXPECT().RecordRequest(mock.Anything, comment.Request{
		ThreadID: "t1", ProjectID: "p1", Slug: "clinic", RequestID: requestKey, PostN: 1, Hash: "h1",
	}).Return(nil).Once()

	posted, err := a.Post(context.Background(), exchange.CommentDraft{
		ProjectID: "p1", Slug: "clinic", Ref: "xpm:point:clinic/1", Field: "name", Text: "Кто?", By: "Аналитик", At: at,
		RequestID: requestKey, Hash: "h1",
	})

	require.NoError(t, err)
	require.Equal(t, &exchange.CommentThread{
		N: 1, Ref: "xpm:point:clinic/1", Field: "name", State: "открыт", Posts: []exchange.CommentPost{{By: "Аналитик", At: at, Text: "Кто?"}},
	}, posted)

	thread := func() []*comment.Thread {
		return []*comment.Thread{{ID: "t1", N: 1, Ref: "xpm:map:clinic", State: comment.StateOpen, Posts: []comment.Post{firstPost}, Version: 1}}
	}
	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(thread(), nil).Once()
	repo.EXPECT().Update(mock.Anything, mock.Anything).Return(nil).Twice()
	repo.EXPECT().RecordRequest(mock.Anything, mock.MatchedBy(func(r comment.Request) bool { return r.PostN == 2 })).Return(nil).Once()
	replied, err := a.Reply(context.Background(), exchange.CommentDraft{
		ProjectID: "p1", Slug: "clinic", N: 1, Text: "Колл-центр", By: "агент", At: at, RequestID: requestKey, Hash: "h2",
	})
	require.NoError(t, err)
	require.Equal(t, exchange.CommentPost{By: "агент", At: at, Text: "Колл-центр"}, replied.Posts[1])

	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(thread(), nil).Once()
	resolved, err := a.SetState(context.Background(), exchange.CommentDraft{ProjectID: "p1", Slug: "clinic", N: 1, State: "решён", By: "Аналитик", At: at})
	require.NoError(t, err)
	require.Equal(t, &exchange.CommentStamp{By: "Аналитик", At: at}, resolved.Resolved)

	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(thread(), nil).Once()
	none, err := a.Recorded(context.Background(), "p1", "clinic", requestKey, "h1")
	require.NoError(t, err)
	require.Nil(t, none)

	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(thread(), nil).Once()
	codec.EXPECT().Format(mock.Anything).Return([]byte("comments\n"), nil).Once()
	file, err := a.File(context.Background(), "p1", "clinic")
	require.NoError(t, err)
	require.Equal(t, []byte("comments\n"), file)
}

// Каждая ошибка записей веток — свой sentinel exchange: нет ветки — нет ветки комментариев, запись не по схеме — не по
// схеме, уже решена или открыта — так же, ключ с другим телом — ключ занят; comment до exchange не доходит.
func TestCommentsAdapter_WriteErrors(t *testing.T) {
	t.Parallel()
	translated := map[error]error{
		comment.ErrNotFound: exchange.ErrNotFound, comment.ErrThreadNotFound: exchange.ErrCommentNotFound,
		comment.ErrInvalidPost: exchange.ErrInvalidPost, comment.ErrAlreadyResolved: exchange.ErrAlreadyResolved,
		comment.ErrNotResolved: exchange.ErrNotResolved, comment.ErrRequestReused: exchange.ErrRequestReused,
		comment.ErrRestoreUnavailable: exchange.ErrRestoreUnavailable,
	}
	for _, method := range []string{
		"Recorded", "PostThread", "ReplyThread", "SetThreadState", "ThreadsFile", "DeleteThread", "RestoreThread", "ThreadsHead",
	} {
		for _, err := range comment.TrustedErrors[method] {
			want, ok := translated[err]
			require.True(t, ok, "%s: %v has no translation", method, err)
			got := mapCommentErr(err)
			require.ErrorIs(t, got, want, "%s: %v", method, err)
			require.NotErrorIs(t, got, err, "%s: %v reaches exchange", method, err)
		}
	}
	a, repo, _ := newCommentsPorts(t)
	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return([]*comment.Thread{}, nil).Once()
	_, err := a.SetState(context.Background(), exchange.CommentDraft{ProjectID: "p1", Slug: "clinic", N: 9, State: "решён"})
	require.ErrorIs(t, err, exchange.ErrCommentNotFound)
	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return([]*comment.Thread{}, nil).Twice()
	_, err = a.Delete(context.Background(), exchange.CommentDraft{ProjectID: "p1", Slug: "clinic", N: 9, By: "агент", At: "2026-12-03T05:00:00Z"})
	require.ErrorIs(t, err, exchange.ErrCommentNotFound)
	_, err = a.Restore(context.Background(), "p1", "clinic", 9)
	require.ErrorIs(t, err, exchange.ErrRestoreUnavailable)
}

// requestKey — ключ запроса записей в кейсах адаптера.
const requestKey = "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a0b"

// Удаление и возврат ветки — в транзакции вызывающего: подпись и время удаления — у отметки, возврат снимает её;
// сводка для опроса — поля comment как есть.
func TestCommentsAdapter_DeleteRestoreHead(t *testing.T) {
	t.Parallel()
	a, repo, _ := newCommentsPorts(t)
	at := "2026-12-03T05:00:00Z"
	changed := time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC)
	thread := func() []*comment.Thread {
		return []*comment.Thread{{
			ID: "t1", N: 1, Ref: "xpm:map:clinic", State: comment.StateOpen, Posts: []comment.Post{firstPost}, Version: 1, UpdatedAt: changed,
		}}
	}
	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(thread(), nil).Once()
	repo.EXPECT().Update(mock.Anything, mock.MatchedBy(func(th *comment.Thread) bool {
		return th.Deleted != nil && *th.Deleted == comment.Stamp{By: "Аналитик", At: at}
	})).Return(nil).Once()

	deleted, err := a.Delete(context.Background(), exchange.CommentDraft{ProjectID: "p1", Slug: "clinic", N: 1, By: "Аналитик", At: at})

	require.NoError(t, err)
	require.Equal(t, 1, deleted.N)

	gone := thread()
	gone[0].Deleted = &comment.Stamp{By: "Аналитик", At: at}
	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(gone, nil).Once()
	repo.EXPECT().Update(mock.Anything, mock.MatchedBy(func(th *comment.Thread) bool { return th.Deleted == nil })).Return(nil).Once()
	restored, err := a.Restore(context.Background(), "p1", "clinic", 1)
	require.NoError(t, err)
	require.Equal(t, []exchange.CommentPost{{By: firstPost.By, At: firstPost.At, Text: firstPost.Text}}, restored.Posts)

	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(thread(), nil).Once()
	head, err := a.Head(context.Background(), "p1", "clinic")
	require.NoError(t, err)
	require.Equal(t, exchange.CommentsHead{Open: 1, ChangedAt: &changed}, head)
}
