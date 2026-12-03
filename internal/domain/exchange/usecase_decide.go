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

// Статусы неразобранной правки после разбора: confirm — подтверждено, reject — отклонено; допущение — неразобранная
// правка агента.
const (
	stateConfirmed = "подтверждено"
	stateRejected  = "отклонено"
	stateAssumed   = "допущение"
)

// opRemove — удаление элемента: удаление допущения на карту не встаёт до подтверждения.
const opRemove = "удаление"

// DecideMapChange — человек разбирает неразобранную правку n карты slug проекта. Столкновение: confirm ставит
// пришедшее на место действующего, reject оставляет действующее. Допущение агента: confirm его принимает — карта
// меняется только его удалениями, reject возвращает его элементы к before. Разбор ложится в журнал правкой с подписью, у
// разобранной правки — статус и разбор; после записи в базу файлы карты догоняют её. Повтор ключа запроса с тем же
// телом отдаёт записанный разбор, с другим — ErrRequestReused; разбор другим ключом — ErrChangeDecided.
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

// decide — разбор в транзакции: замок папки и сверка с диском, повтор ключа, неразобранная правка n из журнала.
// Разбор, который меняет карту (decisionEdit), считается на карте сейчас, ложится в журнал за переносом из файлов,
// проверяется утилитой и пишет карту в базу; разбор, который карту не меняет, — след: его элементы — элементы правки n.
// Почему разбирать нечего, решает журнал.
func (uc *Usecase) decide(ctx context.Context, in DecideMapInput, by, hash string) (*EditMapOutput, error) {
	if _, err := uc.d.Folders.BeginFilesWrite(ctx, in.ProjectID, in.Slug); err != nil {
		return nil, err
	}
	files, err := uc.export(ctx, in.ProjectID, in.Slug)
	if err != nil {
		return nil, err
	}
	loaded, err := uc.d.Folders.BeginWrite(ctx, in.ProjectID, in.Slug, in.Seen, files)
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
	var target *Change
	if i := slices.IndexFunc(j.Pending, func(c Change) bool { return c.N == in.N }); i >= 0 {
		target = &j.Pending[i]
		for _, it := range target.Items {
			draft.Items = append(draft.Items, it.ChangeItem)
		}
	}
	drafts := []Draft{}
	var edit *MapEdit
	if input := decisionEdit(in, target, draft); input != nil {
		replay, err := uc.d.Changes.Replay(ctx, in.ProjectID, in.Slug, by, j.Version)
		if err != nil {
			return nil, err
		}
		input.Journal, input.Taken = replay.Items, replay.Refs
		edit, err = uc.d.Editor.EditMap(ctx, *input)
		switch {
		case errors.Is(err, ErrNothingChanged):
			// Всё уже на карте: разбор ложится без правки карты, его элементы — след.
			edit = nil
		case err != nil:
			return nil, err
		default:
			if drafts, err = withPull(edit.Pull, loaded, in.Slug); err != nil {
				return nil, err
			}
			if target.State == stateCollision || in.Decision == actionReject {
				draft.Items = edit.Items
			}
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

// decisionEdit — правка карты разбором in правки target, черновик разбора — draft с элементами target; nil — разбор
// карту не меняет. Confirm столкновения ставит пришедшее; confirm допущения — его удаления, до подтверждения они не
// действовали, и его формулировки, подтверждённые разбором; reject допущения отменяет остальные его элементы, как
// отмена правки. Reject столкновения и разбор допущения без таких элементов карту не меняют.
func decisionEdit(in DecideMapInput, target *Change, draft Draft) *MapEditInput {
	if target == nil {
		return nil
	}
	items := draft.Items
	removal := func(it ChangeItem) bool { return it.Op == opRemove && it.Field == "" }
	input := &MapEditInput{ProjectID: in.ProjectID, Slug: in.Slug, Action: in.Decision, Ref: mapRef(in.Slug)}
	switch {
	case target.State == stateCollision && in.Decision == actionConfirm:
		input.Incoming = items
	case target.State != stateAssumed:
		return nil
	case in.Decision == actionConfirm:
		input.Incoming = append(slices.DeleteFunc(slices.Clone(items), func(it ChangeItem) bool { return !removal(it) }),
			confirmedClaims(items, draft.By, draft.At)...)
	default:
		input.Action, input.Undo = actionUndo, slices.DeleteFunc(slices.Clone(items), removal)
	}
	if len(input.Incoming) == 0 && len(input.Undo) == 0 {
		return nil
	}
	return input
}

// mapRef — адрес карты целиком: разбор правки — действие над картой.
func mapRef(slug string) string { return "xpm:map:" + slug }

// decisionHash — отпечаток тела запроса разбора: номер столкновения и решение.
func decisionHash(in DecideMapInput) string {
	sum := sha256.Sum256([]byte(strconv.Itoa(in.N) + strconv.Quote(in.Decision)))
	return hex.EncodeToString(sum[:])
}
