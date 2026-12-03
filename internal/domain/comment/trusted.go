package comment

import (
	"context"
	"slices"

	"go.uber.org/fx"

	"git.stit.tech/stit-core/golibinfra/pgkit"
)

type TrustedDeps struct {
	fx.In

	Threads ThreadRepository
	Codec   ThreadsCodec
	Tx      pgkit.Transactor
}

// Trusted — операции comment для обмена с файлами и чтения карт, без policy: решение принял вызывающий, и берут их
// только адаптеры module/ потребителей (archtest).
type Trusted struct {
	d TrustedDeps
}

// TrustedErrors — ошибки каждого метода Trusted, кроме сбоев инфраструктуры: адаптер потребителя переводит ошибки
// методов, которые зовёт; перечень держат тест Trusted и archtest.
var TrustedErrors = map[string][]error{
	"PrepareThreads": {ErrInvalidThread, ErrFormatVersionMismatch},
	"SaveThreads":    {ErrNotFound},
	"ListThreads":    {},
	"ThreadsFile":    {},
	"Recorded":       {ErrRequestReused, ErrThreadNotFound},
	"PostThread":     {ErrNotFound, ErrInvalidPost, ErrRequestReused, ErrThreadNotFound},
	"ReplyThread":    {ErrThreadNotFound, ErrInvalidPost, ErrRequestReused},
	"SetThreadState": {ErrThreadNotFound, ErrAlreadyResolved, ErrNotResolved, ErrInvalidPost},
	"DeleteThread":   {ErrThreadNotFound, ErrInvalidPost},
	"RestoreThread":  {ErrRestoreUnavailable},
	"ThreadsHead":    {},
}

func NewTrusted(d TrustedDeps) *Trusted { return &Trusted{d: d} }

// PrepareThreads — ветки карты slug проекта из файла map.comments.yaml как есть: номера, состояния и записи — из файла;
// source nil — файла нет, веток нет. Только разбор и проверки, без базы: в базу ветки кладёт SaveThreads.
func (t *Trusted) PrepareThreads(_ context.Context, projectID, slug string, source []byte) ([]*Thread, error) {
	if source == nil {
		return []*Thread{}, nil
	}
	doc, err := t.d.Codec.Parse(source)
	if err != nil {
		return nil, err
	}
	return LoadThreads(projectID, slug, doc)
}

// SaveThreads — ветки threads заменяют ветки карты slug проекта в транзакции вызывающего: удалённые раньше уходят, и
// вернуть их уже нельзя. Нет проекта — ErrNotFound.
func (t *Trusted) SaveThreads(ctx context.Context, projectID, slug string, threads []*Thread) error {
	return t.d.Tx.WithTx(ctx, func(txCtx context.Context) error { return t.d.Threads.Replace(txCtx, projectID, slug, threads) })
}

// ListThreads — ветки карты slug проекта под отбором s со счётчиками всех веток карты, без удалённых.
func (t *Trusted) ListThreads(ctx context.Context, projectID, slug string, s Selection) (*Listing, error) {
	threads, err := t.d.Threads.List(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	listing := Select(threads, s)
	return &listing, nil
}

// ThreadsFile — файл комментариев карты slug проекта из базы: ветки, кроме удалённых, по номеру. Веток у карты в базе
// нет — nil: файла нет, пока ему нечего держать.
func (t *Trusted) ThreadsFile(ctx context.Context, projectID, slug string) ([]byte, error) {
	threads, err := t.d.Threads.List(ctx, projectID, slug)
	if err != nil || len(threads) == 0 {
		return nil, err
	}
	return t.d.Codec.Format(FileOf(slug, threads))
}

// Recorded — ветка, которую начал или дописал ключ запроса requestID в карте slug проекта, в нынешнем виде; ключа нет —
// nil. Тело с другим отпечатком hash — ErrRequestReused, ветку удалили — ErrThreadNotFound. Без замка: запись, которая
// легла между чтениями, отдаст повтор под замком.
func (t *Trusted) Recorded(ctx context.Context, projectID, slug, requestID, hash string) (*Thread, error) {
	threads, err := t.d.Threads.List(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	return replay(ctx, t.d.Threads, threads, Request{ProjectID: projectID, Slug: slug, RequestID: requestID, Hash: hash})
}

// PostInput — новая ветка карты slug проекта: адрес, поле (пусто — весь элемент), первая запись и ключ запроса с
// отпечатком тела.
type PostInput struct {
	ProjectID string
	Slug      string
	Ref       string
	Field     string
	Post      Post
	RequestID string
	Hash      string
}

// PostThread — новая ветка в транзакции вызывающего, номер — следующий в карте; повтор ключа с тем же телом — ветка,
// которую он начал. Нет проекта — ErrNotFound, ветка не по схеме — ErrInvalidPost, ключ с другим телом —
// ErrRequestReused, ветку ключа удалили — ErrThreadNotFound.
func (t *Trusted) PostThread(ctx context.Context, in PostInput) (*Thread, error) {
	var out *Thread
	err := t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		threads, err := t.d.Threads.List(txCtx, in.ProjectID, in.Slug)
		if err != nil {
			return err
		}
		key := Request{ProjectID: in.ProjectID, Slug: in.Slug, RequestID: in.RequestID, PostN: 1, Hash: in.Hash}
		if out, err = replay(txCtx, t.d.Threads, threads, key); err != nil || out != nil {
			return err
		}
		th, err := NewThread(in.ProjectID, in.Slug, NextN(threads), in.Ref, in.Field, in.Post)
		if err != nil {
			return err
		}
		if err := t.d.Threads.Insert(txCtx, th); err != nil {
			return err
		}
		out = th
		return remember(txCtx, t.d.Threads, th, key)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ReplyInput — ответ в ветку n карты slug проекта: запись и ключ запроса с отпечатком тела.
type ReplyInput struct {
	ProjectID string
	Slug      string
	N         int
	Post      Post
	RequestID string
	Hash      string
}

// ReplyThread — запись в конец ветки в транзакции вызывающего; повтор ключа с тем же телом — ветка, которую он дописал.
// Ветки нет или она удалена — ErrThreadNotFound, запись не по схеме — ErrInvalidPost, ключ с другим телом —
// ErrRequestReused.
func (t *Trusted) ReplyThread(ctx context.Context, in ReplyInput) (*Thread, error) {
	var out *Thread
	err := t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		threads, err := t.d.Threads.List(txCtx, in.ProjectID, in.Slug)
		if err != nil {
			return err
		}
		key := Request{ProjectID: in.ProjectID, Slug: in.Slug, RequestID: in.RequestID, Hash: in.Hash}
		if out, err = replay(txCtx, t.d.Threads, threads, key); err != nil || out != nil {
			return err
		}
		th, err := Find(threads, in.N)
		if err != nil {
			return err
		}
		if err := th.Reply(in.Post); err != nil {
			return err
		}
		if err := t.d.Threads.Update(txCtx, th); err != nil {
			return err
		}
		out, key.PostN = th, len(th.Posts)
		return remember(txCtx, t.d.Threads, th, key)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// StateInput — состояние ветки n карты slug проекта: решена (Stamp — кто и когда) или открыта снова.
type StateInput struct {
	ProjectID string
	Slug      string
	N         int
	State     string
	Stamp     Stamp
}

// SetThreadState — новое состояние ветки в транзакции вызывающего. Ветки нет или она удалена — ErrThreadNotFound, ветка
// уже в этом состоянии — ErrAlreadyResolved или ErrNotResolved, состояние или отметка не по схеме — ErrInvalidPost.
func (t *Trusted) SetThreadState(ctx context.Context, in StateInput) (*Thread, error) {
	var out *Thread
	err := t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		threads, err := t.d.Threads.List(txCtx, in.ProjectID, in.Slug)
		if err != nil {
			return err
		}
		th, err := Find(threads, in.N)
		if err != nil {
			return err
		}
		if err := th.SetState(in.State, in.Stamp); err != nil {
			return err
		}
		out = th
		return t.d.Threads.Update(txCtx, th)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// replay — ветка ключа запроса key среди threads карты в нынешнем виде; ключа нет или он пуст — nil. Тело с другим
// отпечатком — ErrRequestReused, ветку ключа удалили — ErrThreadNotFound.
func replay(ctx context.Context, repo ThreadRepository, threads []*Thread, key Request) (*Thread, error) {
	if key.RequestID == "" {
		return nil, nil
	}
	r, err := repo.Request(ctx, key.ProjectID, key.Slug, key.RequestID)
	switch {
	case err != nil || r == nil:
		return nil, err
	case r.Hash != key.Hash:
		return nil, ErrRequestReused
	}
	i := slices.IndexFunc(threads, func(t *Thread) bool { return t.ID == r.ThreadID && t.Deleted == nil })
	if i < 0 {
		return nil, ErrThreadNotFound
	}
	return threads[i], nil
}

// remember — ключ запроса key при ветке th, которую он начал или дописал; пустой ключ не пишется.
func remember(ctx context.Context, repo ThreadRepository, th *Thread, key Request) error {
	if key.RequestID == "" {
		return nil
	}
	key.ThreadID = th.ID
	return repo.RecordRequest(ctx, key)
}

// DeleteThread — ветка n удалена в транзакции вызывающего: у отметки — подпись и время. Ветки нет или она уже удалена —
// ErrThreadNotFound, отметка не по схеме — ErrInvalidPost.
func (t *Trusted) DeleteThread(ctx context.Context, in StateInput) (*Thread, error) {
	var out *Thread
	err := t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		threads, err := t.d.Threads.List(txCtx, in.ProjectID, in.Slug)
		if err != nil {
			return err
		}
		th, err := Find(threads, in.N)
		if err != nil {
			return err
		}
		if err := th.Delete(in.Stamp); err != nil {
			return err
		}
		out = th
		return t.d.Threads.Update(txCtx, th)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RestoreThread — удалённая ветка n вернулась в транзакции вызывающего с тем же номером и записями; не удалённая —
// как есть. Ветки с номером n в базе нет — загрузка из файлов заменила ветки — ErrRestoreUnavailable.
func (t *Trusted) RestoreThread(ctx context.Context, projectID, slug string, n int) (*Thread, error) {
	var out *Thread
	err := t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		threads, err := t.d.Threads.List(txCtx, projectID, slug)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(threads, func(th *Thread) bool { return th.N == n })
		if i < 0 {
			return ErrRestoreUnavailable
		}
		out = threads[i]
		if out.Deleted == nil {
			return nil
		}
		out.Deleted = nil
		return t.d.Threads.Update(txCtx, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ThreadsHead — сводка веток карты slug проекта для опроса кабинета: открытые и время последней перемены.
func (t *Trusted) ThreadsHead(ctx context.Context, projectID, slug string) (Head, error) {
	threads, err := t.d.Threads.List(ctx, projectID, slug)
	if err != nil {
		return Head{}, err
	}
	return HeadOf(threads), nil
}
