package http

import (
	"context"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
)

func (h *Handler) createMap(ctx context.Context, in *ExchangeCreateMapInput) (*ExchangeCreateMapOutput, error) {
	card, err := h.uc.CreateMap(ctx, exchange.CreateMapInput{
		ProjectID: in.ID, Name: in.Body.Name, Modality: in.Body.Modality, Actor: in.Body.Actor, Purpose: in.Body.Purpose,
		Start: in.Body.Boundary.Start, End: in.Body.Boundary.End, Context: in.Body.Context, Pair: in.Body.Pair,
		RequestID: in.Body.RequestID,
	})
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	out := &ExchangeCreateMapOutput{}
	out.Body.Data.FromCard(*card)
	return out, nil
}
