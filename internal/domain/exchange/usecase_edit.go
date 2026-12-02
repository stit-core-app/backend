package exchange

import (
	"context"
	"errors"
	"fmt"
	"time"

	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/idkit"
)

// Действия журнала, общие для всех методов: перенос из файлов и отмена своей правки.
const (
	actionPull = "pull"
	actionUndo = "undo"
)

// EditMap — действие человека над картой slug проекта: правка ложится в карту и в журнал с подписью — именем учётной
// записи, после записи в базу файлы карты догоняют её. Карте, которую журнал не объясняет, перед правкой достаётся
// отложенный перенос с подписью и временем загрузки. Повтор ключа запроса с тем же телом отдаёт записанную правку,
// даже если файлы с тех пор изменились, с другим — ErrRequestReused; правку агента кабинет пока не принимает:
// подтвердить её ещё негде.
func (uc *Usecase) EditMap(ctx context.Context, in EditMapInput) (*EditMapOutput, error) {
	caller, ok := identity.From(ctx)
	if !ok {
		return nil, &policy.ForbiddenError{Reason: "no identity"}
	}
	if d := uc.d.Policy.CanEditMap(ctx, caller); !d.IsAllowed {
		return nil, &policy.ForbiddenError{Reason: d.Reason}
	}
	if caller.Agent {
		return nil, ErrAgentEditsDisabled
	}
	if idkit.Validate(in.RequestID) != nil {
		return nil, ErrInvalidRequestID
	}
	hash := bodyHash(in)
	done, err := uc.d.Changes.Recorded(ctx, in.ProjectID, in.Slug, in.RequestID, hash)
	if err != nil || done != nil {
		return done, err
	}
	by, err := uc.d.Signatures.Name(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	var out *EditMapOutput
	err = uc.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		var err error
		out, err = uc.edit(txCtx, in, by, hash)
		return err
	})
	if errors.Is(err, ErrBrokenReference) {
		// Кто ссылается — только здесь: Detail ответа постоянный, а причину отказа 4xx httpkit в лог не пишет.
		uc.d.Log.Warn(ctx, "map edit refused: broken references", "project_id", in.ProjectID, "map", in.Slug, "reason", err.Error())
	}
	if err != nil {
		return nil, err
	}
	uc.d.Log.Info(ctx, "map edited", "project_id", in.ProjectID, "map", in.Slug, "action", in.Action, "n", out.N,
		"version", out.Version, "replayed", out.Replayed)
	if !out.Replayed {
		// Правка записана: обрыв запроса клиентом не останавливает запись её файлов.
		uc.writeFiles(context.WithoutCancel(ctx), in.ProjectID, in.Slug)
	}
	return out, nil
}

// edit — правка в транзакции: замок папки и сверка с диском, журнал для сборки карты и сверка его версии с той, что
// видел автор, — до расчёта: устаревший вид получает 409, а не отказ расчёта, — расчёт правки, перенос и правка в
// журнал, карта в базу. Повтор ключа, который ждал замок папки, пока писал первый запрос, отдаёт его правку до
// расчёта: по карте, где правка уже есть, расчёт отказал бы.
func (uc *Usecase) edit(ctx context.Context, in EditMapInput, by, hash string) (*EditMapOutput, error) {
	// Замок папки — до выгрузки базы: по выгрузке той же версии сверка узнаёт файлы, которые записало само приложение, а
	// их запись не отметилась у папки.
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
	journal, err := uc.d.Changes.Replay(ctx, in.ProjectID, in.Slug, by)
	if err != nil {
		return nil, err
	}
	if in.Expected != journal.Version {
		return nil, ErrStaleVersion
	}
	input := MapEditInput{
		ProjectID: in.ProjectID, Slug: in.Slug, Action: in.Action, Ref: in.Ref, Field: in.Field, Value: in.Value,
		Journal: journal.Items, Taken: journal.Refs,
	}
	if in.Action == actionUndo {
		if input.Undo, err = undoable(journal.Own, in.Value); err != nil {
			return nil, err
		}
	}
	edit, err := uc.d.Editor.EditMap(ctx, input)
	if err != nil {
		return nil, err
	}
	drafts := []Draft{}
	if len(edit.Pull) > 0 {
		if loaded == nil {
			return nil, fmt.Errorf("%w: map %s has a pull without a load stamp", ErrFilesDiverged, in.Slug)
		}
		drafts = append(drafts, Draft{At: stamp(loaded.At), By: loaded.By, Action: actionPull, Items: edit.Pull})
	}
	drafts = append(drafts, Draft{At: stamp(uc.d.Clock.Now()), By: by, Action: in.Action, Items: edit.Items})
	out, err := uc.d.Changes.Record(ctx, RecordInput{
		ProjectID: in.ProjectID, Slug: in.Slug, Expected: in.Expected, RequestID: in.RequestID, Hash: hash, Drafts: drafts,
	})
	if err != nil || out.Replayed {
		return out, err
	}
	if err := uc.check(ctx, in, edit.Source); err != nil {
		return nil, err
	}
	if err := edit.Save(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

// check — итог правки проверен утилитой слоя на снимке форка с картой и журналом из правки; ошибки — отказ, их коды —
// в логе.
func (uc *Usecase) check(ctx context.Context, in EditMapInput, source []byte) error {
	changes, err := uc.d.Changes.File(ctx, in.ProjectID, in.Slug)
	if err != nil {
		return err
	}
	findings, err := uc.d.Strategy.CheckEdit(ctx, in.ProjectID, in.Slug, source, changes)
	if errors.Is(err, ErrEditCheckFailed) {
		codes := []string{}
		for _, f := range findings {
			if f.Severity == severityError {
				codes = append(codes, f.Code)
			}
		}
		uc.d.Log.Warn(ctx, "map edit refused by the layer check", "project_id", in.ProjectID, "map", in.Slug, "codes", codes)
	}
	return err
}

// stamp — время правки в журнале: RFC 3339 в UTC, чтобы одна и та же загрузка давала тот же перенос на любом
// устройстве, в каком бы поясе ни читалась база.
func stamp(at time.Time) string { return at.UTC().Format(time.RFC3339) }
