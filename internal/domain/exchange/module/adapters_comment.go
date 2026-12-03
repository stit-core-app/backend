package module

import (
	"context"
	"errors"

	"git.stit.tech/stit-core-app/backend/internal/domain/comment"
	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
)

// commentsAdapter — порты exchange к домену comment (CommentRestorer, CommentReader, CommentWriter).
type commentsAdapter struct {
	threads *comment.Trusted
}

func newCommentsAdapter(threads *comment.Trusted) *commentsAdapter {
	return &commentsAdapter{threads: threads}
}

// PrepareComments — ветки карты из файла комментариев: разбор и проверки — сразу, запись в базу — возвращённой Save.
func (a *commentsAdapter) PrepareComments(ctx context.Context, projectID, slug string, source []byte) (exchange.Save, error) {
	threads, err := a.threads.PrepareThreads(ctx, projectID, slug, source)
	if err != nil {
		return nil, mapCommentErr(err)
	}
	return func(ctx context.Context) error {
		return mapCommentErr(a.threads.SaveThreads(ctx, projectID, slug, threads))
	}, nil
}

// Comments — ветки карты под отбором со счётчиками всех её веток.
func (a *commentsAdapter) Comments(
	ctx context.Context, projectID, slug string, filter exchange.CommentFilter,
) (*exchange.MapComments, error) {
	l, err := a.threads.ListThreads(ctx, projectID, slug, comment.Selection{Ref: filter.Ref, State: filter.State})
	if err != nil {
		return nil, err
	}
	out := &exchange.MapComments{Open: l.Open, Resolved: l.Resolved, Threads: make([]exchange.CommentThread, len(l.Threads))}
	for i, t := range l.Threads {
		out.Threads[i] = *threadOf(t)
	}
	return out, nil
}

// Head — сводка веток карты для опроса кабинета.
func (a *commentsAdapter) Head(ctx context.Context, projectID, slug string) (exchange.CommentsHead, error) {
	h, err := a.threads.ThreadsHead(ctx, projectID, slug)
	return exchange.CommentsHead(h), err
}

// Recorded — ветка ключа запроса в нынешнем виде; ключа нет — nil.
func (a *commentsAdapter) Recorded(ctx context.Context, projectID, slug, requestID, hash string) (*exchange.CommentThread, error) {
	return written(a.threads.Recorded(ctx, projectID, slug, requestID, hash))
}

// Post — новая ветка в транзакции вызывающего.
func (a *commentsAdapter) Post(ctx context.Context, d exchange.CommentDraft) (*exchange.CommentThread, error) {
	return written(a.threads.PostThread(ctx, comment.PostInput{
		ProjectID: d.ProjectID, Slug: d.Slug, Ref: d.Ref, Field: d.Field, Post: comment.Post{By: d.By, At: d.At, Text: d.Text},
		RequestID: d.RequestID, Hash: d.Hash,
	}))
}

// Reply — запись в конец ветки в транзакции вызывающего.
func (a *commentsAdapter) Reply(ctx context.Context, d exchange.CommentDraft) (*exchange.CommentThread, error) {
	return written(a.threads.ReplyThread(ctx, comment.ReplyInput{
		ProjectID: d.ProjectID, Slug: d.Slug, N: d.N, Post: comment.Post{By: d.By, At: d.At, Text: d.Text},
		RequestID: d.RequestID, Hash: d.Hash,
	}))
}

// SetState — новое состояние ветки в транзакции вызывающего: решает тот, кто пишет, в момент записи.
func (a *commentsAdapter) SetState(ctx context.Context, d exchange.CommentDraft) (*exchange.CommentThread, error) {
	return written(a.threads.SetThreadState(ctx, comment.StateInput{
		ProjectID: d.ProjectID, Slug: d.Slug, N: d.N, State: d.State, Stamp: comment.Stamp{By: d.By, At: d.At},
	}))
}

// Delete — ветка удалена в транзакции вызывающего: удаляет тот, кто пишет, в момент записи.
func (a *commentsAdapter) Delete(ctx context.Context, d exchange.CommentDraft) (*exchange.CommentThread, error) {
	return written(a.threads.DeleteThread(ctx, comment.StateInput{
		ProjectID: d.ProjectID, Slug: d.Slug, N: d.N, Stamp: comment.Stamp{By: d.By, At: d.At},
	}))
}

// Restore — удалённая ветка вернулась в транзакции вызывающего.
func (a *commentsAdapter) Restore(ctx context.Context, projectID, slug string, n int) (*exchange.CommentThread, error) {
	return written(a.threads.RestoreThread(ctx, projectID, slug, n))
}

// File — файл комментариев карты из базы; веток нет — nil.
func (a *commentsAdapter) File(ctx context.Context, projectID, slug string) ([]byte, error) {
	return a.threads.ThreadsFile(ctx, projectID, slug)
}

// written — ветка comment в типах exchange; nil — nil, ошибка — переведённая.
func written(t *comment.Thread, err error) (*exchange.CommentThread, error) {
	if err != nil || t == nil {
		return nil, mapCommentErr(err)
	}
	return threadOf(t), nil
}

// threadOf — ветка comment в типах exchange: поля как есть, отметка решения — копией.
func threadOf(t *comment.Thread) *exchange.CommentThread {
	th := &exchange.CommentThread{
		N: t.N, Ref: t.Ref, Field: t.Field, State: t.State, Posts: make([]exchange.CommentPost, len(t.Posts)),
	}
	for j, p := range t.Posts {
		th.Posts[j] = exchange.CommentPost(p)
	}
	if t.Resolved != nil {
		th.Resolved = &exchange.CommentStamp{By: t.Resolved.By, At: t.Resolved.At}
	}
	return th
}

// mapCommentErr переводит ошибки comment.Trusted в ошибки exchange; nil и сбой инфраструктуры — как есть.
func mapCommentErr(err error) error {
	switch {
	case errors.Is(err, comment.ErrInvalidThread):
		return exchange.ErrInvalidMapFiles
	case errors.Is(err, comment.ErrFormatVersionMismatch):
		return exchange.ErrFormatVersionMismatch
	case errors.Is(err, comment.ErrNotFound):
		return exchange.ErrNotFound
	case errors.Is(err, comment.ErrThreadNotFound):
		return exchange.ErrCommentNotFound
	case errors.Is(err, comment.ErrInvalidPost):
		return exchange.ErrInvalidPost
	case errors.Is(err, comment.ErrAlreadyResolved):
		return exchange.ErrAlreadyResolved
	case errors.Is(err, comment.ErrNotResolved):
		return exchange.ErrNotResolved
	case errors.Is(err, comment.ErrRequestReused):
		return exchange.ErrRequestReused
	case errors.Is(err, comment.ErrRestoreUnavailable):
		return exchange.ErrRestoreUnavailable
	}
	return err
}
