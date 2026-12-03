package module

import (
	"context"
	"errors"
	"slices"
	"testing"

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
	repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
	_, err := a.Comments(context.Background(), "p1", "clinic", exchange.CommentFilter{})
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
