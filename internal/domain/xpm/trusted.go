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
	"PrepareMap": {ErrInvalidMap, ErrBrokenReference, ErrFormatVersionMismatch},
	"SaveMap":    {ErrNotFound},
	"Map":        {ErrNotFound},
	"Heads":      {ErrNotFound},
}

func NewTrusted(d TrustedDeps) *Trusted { return &Trusted{d: d} }

// PrepareMap — карта slug проекта из файла map.yaml как есть: строгий разбор, ссылки внутри карты и порядок списков
// файла. Только разбор и проверки, без базы: в базу карту кладёт SaveMap.
func (t *Trusted) PrepareMap(_ context.Context, projectID, slug string, source []byte) (*Map, error) {
	doc, err := t.d.Codec.Parse(source)
	if err != nil {
		return nil, err
	}
	return NewMap(projectID, slug, doc, source)
}

// SaveMap — карта заменяет прежнюю карту папки в транзакции вызывающего. Нет проекта — ErrNotFound.
func (t *Trusted) SaveMap(ctx context.Context, m *Map) error {
	return t.d.Maps.Save(ctx, m)
}

// Map — карта slug проекта из базы: снимок файла, имя, статус, порядок списков и файл деревом для JSON.
func (t *Trusted) Map(ctx context.Context, projectID, slug string) (*Map, error) {
	m, err := t.d.Maps.Get(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	if m.Tree, err = t.d.Codec.Tree(m.Source); err != nil {
		return nil, err
	}
	return m, nil
}

// Heads — slug, имя и статус карт slugs проекта без снимков файлов; карт, которых нет в базе, в ответе нет.
func (t *Trusted) Heads(ctx context.Context, projectID string, slugs []string) ([]*Map, error) {
	return t.d.Maps.Heads(ctx, projectID, slugs)
}
