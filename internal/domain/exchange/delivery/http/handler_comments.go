package http

import (
	"context"
	"time"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
)

func (h *Handler) listMapComments(ctx context.Context, in *ExchangeMapCommentsInput) (*ExchangeMapCommentsOutput, error) {
	comments, err := h.uc.ListMapComments(ctx, in.ID, in.Map, exchange.CommentFilter{Ref: in.Ref, State: in.State})
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	out := &ExchangeMapCommentsOutput{}
	out.Body.Data.FromComments(in.Map, comments)
	return out, nil
}

func (h *Handler) postComment(ctx context.Context, in *ExchangePostCommentInput) (*ExchangeCommentThreadOutput, error) {
	t, err := h.uc.PostComment(ctx, exchange.PostCommentInput{
		ProjectID: in.ID, Slug: in.Map, Ref: in.Body.Ref, Field: in.Body.Field, Text: in.Body.Text, Seen: in.Body.SeenLoad,
		RequestID: in.Body.RequestID,
	})
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	return threadOutput(t), nil
}

func (h *Handler) replyComment(ctx context.Context, in *ExchangeReplyCommentInput) (*ExchangeCommentThreadOutput, error) {
	t, err := h.uc.ReplyComment(ctx, exchange.ReplyCommentInput{
		ProjectID: in.ID, Slug: in.Map, N: in.N, Text: in.Body.Text, Seen: in.Body.SeenLoad, RequestID: in.Body.RequestID,
	})
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	return threadOutput(t), nil
}

func (h *Handler) setCommentState(ctx context.Context, in *ExchangeCommentStateInput) (*ExchangeCommentThreadOutput, error) {
	t, err := h.uc.SetCommentState(ctx, exchange.CommentStateInput{
		ProjectID: in.ID, Slug: in.Map, N: in.N, State: in.Body.State, Seen: in.Body.SeenLoad,
	})
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	return threadOutput(t), nil
}

func (h *Handler) deleteComment(ctx context.Context, in *ExchangeDeleteCommentInput) (*struct{}, error) {
	var seen *time.Time
	if !in.SeenLoad.IsZero() {
		seen = &in.SeenLoad
	}
	if err := h.uc.DeleteComment(ctx, exchange.CommentRefInput{ProjectID: in.ID, Slug: in.Map, N: in.N, Seen: seen}); err != nil {
		return nil, exchangeErrors.Map(err)
	}
	return &struct{}{}, nil
}

func (h *Handler) restoreComment(ctx context.Context, in *ExchangeRestoreCommentInput) (*ExchangeCommentThreadOutput, error) {
	t, err := h.uc.RestoreComment(ctx, exchange.CommentRefInput{ProjectID: in.ID, Slug: in.Map, N: in.N, Seen: in.Body.SeenLoad})
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	return threadOutput(t), nil
}

// threadOutput — ответ записи комментария: ветка в форме листа комментариев.
func threadOutput(t *exchange.CommentThread) *ExchangeCommentThreadOutput {
	out := &ExchangeCommentThreadOutput{}
	out.Body.Data.FromThread(t)
	return out
}
