package comment

import (
	"context"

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
