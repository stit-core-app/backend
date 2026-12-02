package xpm

import (
	"context"

	"go.uber.org/fx"
)

type TrustedDeps struct {
	fx.In

	Maps  MapRepository
	Codec MapCodec
}

// Trusted — операции xpm для обмена с файлами, без policy: решение принял вызывающий, и берут их только адаптеры
// module/ потребителей (archtest).
type Trusted struct {
	d TrustedDeps
}

// TrustedErrors — ошибки каждого метода Trusted, кроме сбоев инфраструктуры: адаптер потребителя переводит ошибки
// методов, которые зовёт; перечень держат тест Trusted и archtest.
var TrustedErrors = map[string][]error{
	"RestoreMap": {ErrInvalidMap, ErrBrokenReference, ErrFormatVersionMismatch, ErrNotFound},
	"Map":        {ErrNotFound},
}

func NewTrusted(d TrustedDeps) *Trusted { return &Trusted{d: d} }

// RestoreMap — карта slug проекта из файла map.yaml как есть: строгий разбор, ссылки внутри карты и порядок списков
// файла; карта заменяет прежнюю в транзакции вызывающего. Нет проекта — ErrNotFound.
func (t *Trusted) RestoreMap(ctx context.Context, projectID, slug string, source []byte) (*Map, error) {
	doc, err := t.d.Codec.Parse(source)
	if err != nil {
		return nil, err
	}
	m, err := NewMap(projectID, slug, doc, source)
	if err != nil {
		return nil, err
	}
	if err := t.d.Maps.Save(ctx, m); err != nil {
		return nil, err
	}
	return m, nil
}

// Map — карта slug проекта из базы: снимок файла, имя, статус и порядок списков.
func (t *Trusted) Map(ctx context.Context, projectID, slug string) (*Map, error) {
	return t.d.Maps.Get(ctx, projectID, slug)
}
