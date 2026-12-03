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

// Действия журнала, общие для всех методов: перенос из файлов, отмена своей правки и разбор столкновения.
const (
	actionPull    = "pull"
	actionUndo    = "undo"
	actionConfirm = "confirm"
	actionReject  = "reject"
)

// stateCollision — статус правки, которая легла столкновением: на карту она не встала до разбора.
const stateCollision = "столкновение"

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
	if err != nil {
		return nil, err
	}
	if done != nil {
		return uc.placed(ctx, in.ProjectID, in.Slug, done)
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
		"version", out.Version, "state", out.State, "replayed", out.Replayed)
	if !out.Replayed {
		// Правка записана: обрыв запроса клиентом не останавливает запись её файлов.
		uc.writeFiles(context.WithoutCancel(ctx), in.ProjectID, in.Slug)
	}
	return uc.placed(ctx, in.ProjectID, in.Slug, out)
}

// placed — элементы правки out с местами на карте сейчас: значение места и действующая правка — у правки, вставшей на
// карту, это она сама, у столкновения и reject — правка, чьё значение стоит на месте.
func (uc *Usecase) placed(ctx context.Context, projectID, slug string, out *EditMapOutput) (*EditMapOutput, error) {
	plain := make([]ChangeItem, len(out.Items))
	for i, it := range out.Items {
		plain[i] = it.ChangeItem
	}
	items, err := uc.d.Journal.Placed(ctx, projectID, slug, plain)
	if err != nil {
		return nil, err
	}
	if err := uc.current(ctx, projectID, slug, items); err != nil {
		return nil, err
	}
	out.Items = items
	return out, nil
}

// current — значения мест элементов правок changes на карте slug проекта сейчас: одним чтением карты на все правки.
func (uc *Usecase) current(ctx context.Context, projectID, slug string, changes ...[]PlacedItem) error {
	plain := []ChangeItem{}
	for _, items := range changes {
		for _, it := range items {
			plain = append(plain, it.ChangeItem)
		}
	}
	if len(plain) == 0 {
		return nil
	}
	values, err := uc.d.MapRead.Values(ctx, projectID, slug, plain)
	if err != nil {
		return err
	}
	for _, items := range changes {
		for i := range items {
			items[i].Current, values = values[0], values[1:]
		}
	}
	return nil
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
	journal, err := uc.d.Changes.Replay(ctx, in.ProjectID, in.Slug, by, in.Expected)
	if err != nil {
		return nil, err
	}
	if in.Expected > journal.Version {
		return nil, ErrVersionAhead
	}
	input := MapEditInput{
		ProjectID: in.ProjectID, Slug: in.Slug, Action: in.Action, Ref: in.Ref, Field: in.Field, Value: in.Value,
		Journal: journal.Items, Taken: journal.Refs,
	}
	expected := in.Expected
	switch {
	case in.Action == actionUndo:
		own, err := undoable(journal.Own, in.Value)
		if err != nil {
			return nil, err
		}
		if input.Undo, input.Restore, err = uc.undoing(ctx, in, own); err != nil {
			return nil, err
		}
		// Отмена сверяет свои элементы с картой сейчас и столкновением не ложится.
		expected = journal.Version
	case journal.View != nil:
		input.View = journal.View
		seen, err := uc.d.Editor.PlanView(ctx, input)
		if err != nil {
			return nil, err
		}
		collides, err := uc.d.Changes.Collides(ctx, in.ProjectID, in.Slug, expected, seen.Items)
		if err != nil {
			return nil, err
		}
		if collides {
			return uc.collide(ctx, in, by, hash, input, seen, loaded)
		}
	}
	edit, err := uc.d.Editor.EditMap(ctx, input)
	if errors.Is(err, ErrNothingChanged) && len(input.Restore) > 0 {
		// Разбор карту не менял — его отмена тоже след: элементы разбора как есть, карта в базе та же.
		return uc.d.Changes.Record(ctx, RecordInput{
			ProjectID: in.ProjectID, Slug: in.Slug, Expected: expected, RequestID: in.RequestID, Hash: hash,
			Drafts: []Draft{{At: stamp(uc.d.Clock.Now()), By: by, Action: in.Action, Items: journal.Own.Items}},
		})
	}
	if err != nil {
		return nil, err
	}
	drafts, err := withPull(edit.Pull, loaded, in.Slug)
	if err != nil {
		return nil, err
	}
	drafts = append(drafts, Draft{At: stamp(uc.d.Clock.Now()), By: by, Action: in.Action, Items: edit.Items})
	out, err := uc.d.Changes.Record(ctx, RecordInput{
		ProjectID: in.ProjectID, Slug: in.Slug, Expected: expected, RequestID: in.RequestID, Hash: hash, Drafts: drafts,
	})
	if err != nil || out.Replayed {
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

// undoing — что отменяет отмена own: у правки — её элементы, у разбора — действующие правки без него (Restore), если
// его элементы не меняли после него, иначе ErrElementChanged: отмена затёрла бы позднее изменение.
func (uc *Usecase) undoing(ctx context.Context, in EditMapInput, own *OwnChange) ([]ChangeItem, []ChangeItem, error) {
	if !undoesDecision(own) {
		return own.Items, nil, nil
	}
	changed, err := uc.d.Changes.Collides(ctx, in.ProjectID, in.Slug, own.N, own.Items)
	switch {
	case err != nil:
		return nil, nil, err
	case changed:
		return nil, nil, ErrElementChanged
	}
	return nil, own.Restore, nil
}

// collide — правка, посчитанная на виде автора, ложится в журнал столкновением: на карту она не встаёт, карта в базе
// не меняется, перенос из файлов — перед ней. Всё пришедшее уже на карте сейчас — столкновения нет, правка ничего не
// меняет, а устойчивую карту не правят и столкновением: так решает подтверждение input на карте сейчас. Журнал под
// замком сверяет правку сам: запись без столкновения — сбой.
func (uc *Usecase) collide(ctx context.Context, in EditMapInput, by, hash string, input MapEditInput, seen *MapEdit, loaded *Stamp) (*EditMapOutput, error) {
	input.Action, input.Ref, input.Field, input.Value, input.View, input.Incoming = actionConfirm, mapRef(in.Slug), "", nil, nil, seen.Items
	if _, err := uc.d.Editor.EditMap(ctx, input); errors.Is(err, ErrNothingChanged) || errors.Is(err, ErrMapStable) {
		return nil, err
	}
	drafts, err := withPull(seen.Pull, loaded, in.Slug)
	if err != nil {
		return nil, err
	}
	drafts = append(drafts, Draft{At: stamp(uc.d.Clock.Now()), By: by, Action: in.Action, Items: seen.Items})
	out, err := uc.d.Changes.Record(ctx, RecordInput{
		ProjectID: in.ProjectID, Slug: in.Slug, Expected: in.Expected, RequestID: in.RequestID, Hash: hash, Drafts: drafts,
	})
	switch {
	case err != nil || out.Replayed:
		return out, err
	case out.State != stateCollision:
		return nil, fmt.Errorf("%w: a colliding edit of map %s is recorded as change %d without a collision",
			ErrFilesDiverged, in.Slug, out.N)
	}
	return out, nil
}

// withPull — перенос из файлов первой правкой с подписью и временем загрузки loaded; пусто — журнал объяснял карту.
func withPull(pull []ChangeItem, loaded *Stamp, slug string) ([]Draft, error) {
	if len(pull) == 0 {
		return []Draft{}, nil
	}
	if loaded == nil {
		return nil, fmt.Errorf("%w: map %s has a pull without a load stamp", ErrFilesDiverged, slug)
	}
	return []Draft{{At: stamp(loaded.At), By: loaded.By, Action: actionPull, Items: pull}}, nil
}

// check — итог правки проверен утилитой слоя на снимке форка с картой и журналом из правки; ошибки — отказ, их коды —
// в логе.
func (uc *Usecase) check(ctx context.Context, projectID, slug string, source []byte) error {
	changes, err := uc.d.Changes.File(ctx, projectID, slug)
	if err != nil {
		return err
	}
	findings, err := uc.d.Strategy.CheckEdit(ctx, projectID, slug, source, changes)
	if errors.Is(err, ErrEditCheckFailed) {
		codes := []string{}
		for _, f := range findings {
			if f.Severity == severityError {
				codes = append(codes, f.Code)
			}
		}
		uc.d.Log.Warn(ctx, "map edit refused by the layer check", "project_id", projectID, "map", slug, "codes", codes)
	}
	return err
}

// stamp — время правки в журнале: RFC 3339 в UTC, чтобы одна и та же загрузка давала тот же перенос на любом
// устройстве, в каком бы поясе ни читалась база.
func stamp(at time.Time) string { return at.UTC().Format(time.RFC3339) }
