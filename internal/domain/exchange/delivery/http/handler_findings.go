package http

import (
	"context"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
)

func (h *Handler) listMapFindings(ctx context.Context, in *ExchangeMapInput) (*ExchangeMapFindingsOutput, error) {
	view, err := h.uc.ListMapFindings(ctx, in.ID, in.Map)
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	out := &ExchangeMapFindingsOutput{}
	out.Body.Data.FromView(view)
	return out, nil
}

func (h *Handler) syncAuditFindings(ctx context.Context, in *ExchangeSyncFindingsInput) (*ExchangeSyncFindingsOutput, error) {
	run := exchange.SyncFindingsInput{
		ProjectID: in.ID, Slug: in.Map, Audit: in.Audit, Lenses: in.Body.Lenses, Refs: in.Body.Refs, At: in.Body.At,
		Seen: in.Body.SeenLoad, Findings: make([]exchange.RunFinding, len(in.Body.Findings)),
	}
	for i, f := range in.Body.Findings {
		run.Findings[i] = exchange.RunFinding{
			FindingKey: exchange.FindingKey{Code: f.Code, Ref: f.Ref, Field: f.Field}, Lens: f.Lens, Severity: f.Severity,
			Title: f.Title, Risk: f.Risk, Suggestion: f.Suggestion, Evidence: f.Evidence,
		}
	}
	synced, err := h.uc.SyncAuditFindings(ctx, run)
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	out := &ExchangeSyncFindingsOutput{}
	out.Body.Data.FromSync(synced)
	return out, nil
}

func (h *Handler) answerFinding(ctx context.Context, in *ExchangeAnswerFindingInput) (*ExchangeAnswerFindingOutput, error) {
	key := exchange.FindingKey{Code: in.Body.Code, Ref: in.Body.Ref}
	if in.Body.Field != nil {
		key.Field = *in.Body.Field
	}
	answered, err := h.uc.AnswerFinding(ctx, exchange.AnswerFindingInput{
		ProjectID: in.ID, Slug: in.Map, FindingKey: key, Answer: in.Body.Answer, Why: in.Body.Why, Seen: in.Body.SeenLoad,
	})
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	out := &ExchangeAnswerFindingOutput{}
	out.Body.Data.FromItem(*answered)
	return out, nil
}
