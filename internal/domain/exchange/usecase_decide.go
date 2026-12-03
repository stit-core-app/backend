package exchange

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"

	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/idkit"
)

// Статусы столкновения после разбора: confirm — подтверждено, reject — отклонено.
const (
	stateConfirmed = "подтверждено"
	stateRejected  = "отклонено"
)

// DecideMapChange — человек разбирает столкновение n карты slug проекта: confirm ставит пришедшее на место
// действующего, reject оставляет действующее. Разбор ложится в журнал правкой с подписью, у столкновения — статус и
// разбор; после записи в базу файлы карты догоняют её. Повтор ключа запроса с тем же телом отдаёт записанный разбор,
// с другим — ErrRequestReused; разбор другим ключом — ErrChangeDecided.
func (uc *Usecase) DecideMapChange(ctx context.Context, in DecideMapInput) (*DecideMapOutput, error) {
	caller, ok := identity.From(ctx)
	if !ok {
		return nil, &policy.ForbiddenError{Reason: "no identity"}
	}
	if d := uc.d.Policy.CanEditMap(ctx, caller); !d.IsAllowed {
		return nil, &policy.ForbiddenError{Reason: d.Reason}
	}
	switch {
	case caller.Agent:
		return nil, ErrAgentCannotDecide
	case idkit.Validate(in.RequestID) != nil:
		return nil, ErrInvalidRequestID
	case in.Decision != actionConfirm && in.Decision != actionReject:
		return nil, ErrInvalidEdit
	}
	by, err := uc.d.Signatures.Name(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	var out *EditMapOutput
	err = uc.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		var err error
		out, err = uc.decide(txCtx, in, by, decisionHash(in))
		return err
	})
	if errors.Is(err, ErrBrokenReference) {
		uc.d.Log.Warn(ctx, "map change decision refused: broken references", "project_id", in.ProjectID, "map", in.Slug,
			"reason", err.Error())
	}
	if err != nil {
		return nil, err
	}
	uc.d.Log.Info(ctx, "map change decided", "project_id", in.ProjectID, "map", in.Slug, "n", in.N, "decision", in.Decision,
		"change", out.N, "replayed", out.Replayed)
	if !out.Replayed {
		uc.writeFiles(context.WithoutCancel(ctx), in.ProjectID, in.Slug)
	}
	if out, err = uc.placed(ctx, in.ProjectID, in.Slug, out); err != nil {
		return nil, err
	}
	state := stateRejected
	if in.Decision == actionConfirm {
		state = stateConfirmed
	}
	return &DecideMapOutput{Change: *out, Decided: in.N, State: state}, nil
}

// decide — разбор в транзакции: замок папки и сверка с диском, повтор ключа, столкновение n из журнала. Confirm
// считает пришедшее на карте сейчас — только расходящиеся места, ложится в журнал за переносом из файлов, проверяется
// утилитой и пишет карту в базу; reject и confirm, чьё пришедшее уже на карте, карту не меняют — их элементы те же,
// что у столкновения. Почему разбирать нечего, решает журнал.
func (uc *Usecase) decide(ctx context.Context, in DecideMapInput, by, hash string) (*EditMapOutput, error) {
	if _, err := uc.d.Folders.BeginFilesWrite(ctx, in.ProjectID, in.Slug); err != nil {
		return nil, err
	}
	source, changes, err := uc.export(ctx, in.ProjectID, in.Slug)
	if err != nil {
		return nil, err
	}
	loaded, err := uc.d.Folders.BeginWrite(ctx, in.ProjectID, in.Slug, in.Seen, source, changes)
	if err != nil {
		return nil, err
	}
	if done, err := uc.d.Changes.Recorded(ctx, in.ProjectID, in.Slug, in.RequestID, hash); err != nil || done != nil {
		return done, err
	}
	j, err := uc.d.Journal.Journal(ctx, in.ProjectID, in.Slug)
	if err != nil {
		return nil, err
	}
	draft := Draft{At: stamp(uc.d.Clock.Now()), By: by, Action: in.Decision, Items: []ChangeItem{}}
	if i := slices.IndexFunc(j.Pending, func(c Change) bool { return c.N == in.N && c.State == stateCollision }); i >= 0 {
		for _, it := range j.Pending[i].Items {
			draft.Items = append(draft.Items, it.ChangeItem)
		}
	}
	drafts := []Draft{}
	var edit *MapEdit
	if in.Decision == actionConfirm && len(draft.Items) > 0 {
		replay, err := uc.d.Changes.Replay(ctx, in.ProjectID, in.Slug, by, j.Version)
		if err != nil {
			return nil, err
		}
		edit, err = uc.d.Editor.EditMap(ctx, MapEditInput{
			ProjectID: in.ProjectID, Slug: in.Slug, Action: actionConfirm, Ref: mapRef(in.Slug),
			Journal: replay.Items, Taken: replay.Refs, Incoming: draft.Items,
		})
		switch {
		case errors.Is(err, ErrNothingChanged):
			// Пришедшее уже на карте: подтверждение ложится без правки карты, элементы — как у столкновения.
			edit = nil
		case err != nil:
			return nil, err
		default:
			if drafts, err = withPull(edit.Pull, loaded, in.Slug); err != nil {
				return nil, err
			}
			draft.Items = edit.Items
		}
	}
	out, err := uc.d.Changes.Decide(ctx, DecideInput{
		ProjectID: in.ProjectID, Slug: in.Slug, N: in.N, RequestID: in.RequestID, Hash: hash, Drafts: append(drafts, draft),
	})
	if err != nil || edit == nil || out.Replayed {
		return out, err
	}
	if err := uc.check(ctx, in.ProjectID, in.Slug, edit.Source); err != nil {
		return nil, err
	}
	if err := edit.Save(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

// mapRef — адрес карты целиком: подтверждение столкновения — действие над картой.
func mapRef(slug string) string { return "xpm:map:" + slug }

// decisionHash — отпечаток тела запроса разбора: номер столкновения и решение.
func decisionHash(in DecideMapInput) string {
	sum := sha256.Sum256([]byte(strconv.Itoa(in.N) + strconv.Quote(in.Decision)))
	return hex.EncodeToString(sum[:])
}
