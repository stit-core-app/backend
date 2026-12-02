package journal

import (
	"context"

	"go.uber.org/fx"

	"git.stit.tech/stit-core/golibinfra/pgkit"
)

type TrustedDeps struct {
	fx.In

	Journals JournalRepository
	Codec    JournalCodec
	Tx       pgkit.Transactor
}

// Trusted — операции journal для обмена с файлами и чтения карт, без policy: решение принял вызывающий, и берут их
// только адаптеры module/ потребителей (archtest).
type Trusted struct {
	d TrustedDeps
}

// TrustedErrors — ошибки каждого метода Trusted, кроме сбоев инфраструктуры: адаптер потребителя переводит ошибки
// методов, которые зовёт; перечень держат тест Trusted и archtest.
var TrustedErrors = map[string][]error{
	"RestoreJournal": {ErrInvalidJournal, ErrFormatVersionMismatch, ErrNotFound},
	"Journal":        {ErrNotFound},
}

func NewTrusted(d TrustedDeps) *Trusted { return &Trusted{d: d} }

// RestoreJournal — журнал карты slug проекта из файла map.changes.yaml как есть: номера, время, авторы и разбор правок
// — из файла; source nil — файла нет, журнал пуст. Журнал заменяет прежний в транзакции вызывающего. Нет проекта —
// ErrNotFound.
func (t *Trusted) RestoreJournal(ctx context.Context, projectID, slug string, source []byte) (*Journal, error) {
	doc := Document{MapRef: "xpm:map:" + slug}
	if source != nil {
		var err error
		if doc, err = t.d.Codec.Parse(source); err != nil {
			return nil, err
		}
	}
	j, err := NewJournal(projectID, slug, doc, source)
	if err != nil {
		return nil, err
	}
	if err := t.d.Tx.WithTx(ctx, func(txCtx context.Context) error { return t.d.Journals.Save(txCtx, j) }); err != nil {
		return nil, err
	}
	return j, nil
}

// Journal — журнал карты slug проекта: версия, неразобранные правки и занятые элементы.
func (t *Trusted) Journal(ctx context.Context, projectID, slug string) (*Journal, error) {
	return t.d.Journals.Get(ctx, projectID, slug)
}
