package module

import (
	"context"
	"errors"

	"git.stit.tech/stit-core-app/backend/internal/domain/comment"
	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
)

// commentsAdapter — порты exchange к домену comment (CommentRestorer, CommentReader).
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
		th := exchange.CommentThread{
			N: t.N, Ref: t.Ref, Field: t.Field, State: t.State, Posts: make([]exchange.CommentPost, len(t.Posts)),
		}
		for j, p := range t.Posts {
			th.Posts[j] = exchange.CommentPost(p)
		}
		if t.Resolved != nil {
			th.Resolved = &exchange.CommentStamp{By: t.Resolved.By, At: t.Resolved.At}
		}
		out.Threads[i] = th
	}
	return out, nil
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
	}
	return err
}
