package exchange

import (
	"context"
	"slices"
	"strconv"
	"time"

	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/idkit"
)

// ListMapComments — ветки комментариев карты slug проекта по отбору filter со счётчиками всех её веток: сначала
// открытые, потом решённые, внутри — по номеру; ветка элемента, которого на карте нет, отмечена. Только чтение; карты
// нет — ErrMapNotFound.
func (uc *Usecase) ListMapComments(ctx context.Context, projectID, slug string, filter CommentFilter) (*MapComments, error) {
	if err := uc.authorizeRead(ctx); err != nil {
		return nil, err
	}
	folders, err := uc.d.Folders.List(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(folders, func(f Folder) bool { return f.Slug == slug }) {
		return nil, ErrMapNotFound
	}
	j, err := uc.d.Journal.Journal(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	refs, err := uc.d.MapRead.Refs(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	out, err := uc.d.Threads.Comments(ctx, projectID, slug, filter)
	if err != nil {
		return nil, err
	}
	for i := range out.Threads {
		out.Threads[i].Removed = removed(out.Threads[i].Ref, slug, refs, j.Locked)
	}
	return out, nil
}

// PostComment — новая ветка комментариев карты у элемента, который есть на карте или ждёт разбора правки агента, у
// карты целиком или у подготовки; поле — первого уровня схемы вида, иначе ErrInvalidPost. Запись идёт воротами
// правки (commentWrite); повтор ключа запроса с тем же телом отдаёт ветку, которую он начал.
func (uc *Usecase) PostComment(ctx context.Context, in PostCommentInput) (*CommentThread, error) {
	w := commentWrite{
		projectID: in.ProjectID, slug: in.Slug, seen: in.Seen, keyed: true, requestID: in.RequestID,
		hash: commentHash("post", in.Ref, in.Field, in.Text),
	}
	return uc.comment(ctx, w, func(ctx context.Context, by string, refs, locked []string) (*CommentThread, error) {
		if !commentTarget(in.Ref, in.Field, in.Slug, refs, locked, uc.d.MapRead.Fields(kindOf(in.Ref))) {
			return nil, ErrInvalidPost
		}
		return uc.d.Posts.Post(ctx, CommentDraft{
			ProjectID: in.ProjectID, Slug: in.Slug, Ref: in.Ref, Field: in.Field, Text: in.Text, By: by,
			At: stamp(uc.d.Clock.Now()), RequestID: in.RequestID, Hash: w.hash,
		})
	})
}

// ReplyComment — ответ в конец ветки n, и в ветку элемента, которого на карте уже нет; время ответа не раньше прошлой
// записи. Ветки нет или она удалена — ErrCommentNotFound. Запись идёт воротами правки (commentWrite); повтор ключа
// запроса с тем же телом отдаёт ветку, которую он дописал.
func (uc *Usecase) ReplyComment(ctx context.Context, in ReplyCommentInput) (*CommentThread, error) {
	w := commentWrite{
		projectID: in.ProjectID, slug: in.Slug, seen: in.Seen, keyed: true, requestID: in.RequestID,
		hash: commentHash("reply", strconv.Itoa(in.N), "", in.Text),
	}
	return uc.comment(ctx, w, func(ctx context.Context, by string, _, _ []string) (*CommentThread, error) {
		return uc.d.Posts.Reply(ctx, CommentDraft{
			ProjectID: in.ProjectID, Slug: in.Slug, N: in.N, Text: in.Text, By: by, At: stamp(uc.d.Clock.Now()),
			RequestID: in.RequestID, Hash: w.hash,
		})
	})
}

// SetCommentState — ветка n решена (кто и когда — подпись и время записи) или открыта снова. Ветки нет —
// ErrCommentNotFound, ветка уже в этом состоянии — ErrAlreadyResolved или ErrNotResolved. Запись идёт воротами
// правки (commentWrite).
func (uc *Usecase) SetCommentState(ctx context.Context, in CommentStateInput) (*CommentThread, error) {
	w := commentWrite{projectID: in.ProjectID, slug: in.Slug, seen: in.Seen}
	return uc.comment(ctx, w, func(ctx context.Context, by string, _, _ []string) (*CommentThread, error) {
		return uc.d.Posts.SetState(ctx, CommentDraft{
			ProjectID: in.ProjectID, Slug: in.Slug, N: in.N, State: in.State, By: by, At: stamp(uc.d.Clock.Now()),
		})
	})
}

// DeleteComment — ветка n удалена: уходит из листа и файла, номер не выдаётся снова; вернуть её — RestoreComment, пока
// карту не загрузили из файлов. Ветки нет или она уже удалена — ErrCommentNotFound. Запись идёт воротами правки
// (commentWrite).
func (uc *Usecase) DeleteComment(ctx context.Context, in CommentRefInput) error {
	w := commentWrite{projectID: in.ProjectID, slug: in.Slug, seen: in.Seen}
	_, err := uc.comment(ctx, w, func(ctx context.Context, by string, _, _ []string) (*CommentThread, error) {
		return uc.d.Posts.Delete(ctx, CommentDraft{
			ProjectID: in.ProjectID, Slug: in.Slug, N: in.N, By: by, At: stamp(uc.d.Clock.Now()),
		})
	})
	return err
}

// RestoreComment — удалённая ветка n вернулась с тем же номером и записями («Отменить» после удаления); не удалённая —
// как есть. Карту с тех пор загрузили из файлов — ErrRestoreUnavailable. Запись идёт воротами правки (commentWrite).
func (uc *Usecase) RestoreComment(ctx context.Context, in CommentRefInput) (*CommentThread, error) {
	w := commentWrite{projectID: in.ProjectID, slug: in.Slug, seen: in.Seen}
	return uc.comment(ctx, w, func(ctx context.Context, _ string, _, _ []string) (*CommentThread, error) {
		return uc.d.Posts.Restore(ctx, in.ProjectID, in.Slug, in.N)
	})
}

// commentWrite — запись комментария в карту slug проекта с вида, открытого после загрузки seen; keyed — у записи ключ
// запроса requestID с отпечатком тела hash.
type commentWrite struct {
	projectID string
	slug      string
	seen      *time.Time
	keyed     bool
	requestID string
	hash      string
}

// comment — запись комментария воротами правки карты. До транзакции — роль, ключ запроса и его повтор, подпись: из
// настроек кабинета, у сессии агента — «агент». В транзакции — замок папки, сверка файлов с выгрузкой базы, вида — с
// последней загрузкой и карты — с доступом (только чтение — ErrReadOnly), затем write с подписью, адресами карты и
// элементами неразобранных правок. Журнал правок и версия карты не меняются, на устойчивой карте комментарии
// пишутся. После записи в базу файлы карты догоняют её.
func (uc *Usecase) comment(
	ctx context.Context, w commentWrite, write func(ctx context.Context, by string, refs, locked []string) (*CommentThread, error),
) (*CommentThread, error) {
	caller, ok := identity.From(ctx)
	if !ok {
		return nil, &policy.ForbiddenError{Reason: "no identity"}
	}
	if d := uc.d.Policy.CanEditMap(ctx, caller); !d.IsAllowed {
		return nil, &policy.ForbiddenError{Reason: d.Reason}
	}
	if w.keyed {
		if idkit.Validate(w.requestID) != nil {
			return nil, ErrInvalidRequestID
		}
		done, err := uc.d.Posts.Recorded(ctx, w.projectID, w.slug, w.requestID, w.hash)
		if err != nil || done != nil {
			return uc.marked(ctx, w.projectID, w.slug, done, err)
		}
	}
	by := loader
	if !caller.Agent {
		name, err := uc.d.Signatures.Name(ctx, caller.UserID)
		if err != nil {
			return nil, err
		}
		by = name
	}
	var out *CommentThread
	err := uc.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		if _, err := uc.d.Folders.BeginFilesWrite(txCtx, w.projectID, w.slug); err != nil {
			return err
		}
		files, err := uc.export(txCtx, w.projectID, w.slug)
		if err != nil {
			return err
		}
		if _, err := uc.d.Folders.BeginWrite(txCtx, w.projectID, w.slug, w.seen, files); err != nil {
			return err
		}
		j, err := uc.d.Journal.Journal(txCtx, w.projectID, w.slug)
		if err != nil {
			return err
		}
		refs, err := uc.d.MapRead.Refs(txCtx, w.projectID, w.slug)
		if err != nil {
			return err
		}
		if out, err = write(txCtx, by, refs, j.Locked); err != nil {
			return err
		}
		out.Removed = removed(out.Ref, w.slug, refs, j.Locked)
		return nil
	})
	if err != nil {
		return nil, err
	}
	uc.d.Log.Info(ctx, "map comment written", "project_id", w.projectID, "map", w.slug, "comment", out.N)
	// Запись в базе: обрыв запроса клиентом не останавливает запись файлов карты.
	uc.writeFiles(context.WithoutCancel(ctx), w.projectID, w.slug)
	return out, nil
}

// marked — ветка повтора ключа запроса с отметкой, есть ли её элемент на карте; ошибка повтора — как есть.
func (uc *Usecase) marked(ctx context.Context, projectID, slug string, t *CommentThread, err error) (*CommentThread, error) {
	if err != nil {
		return nil, err
	}
	j, err := uc.d.Journal.Journal(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	refs, err := uc.d.MapRead.Refs(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	t.Removed = removed(t.Ref, slug, refs, j.Locked)
	return t, nil
}
