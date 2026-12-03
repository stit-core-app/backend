package http

import (
	"context"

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
