package xpm

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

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
	"DeleteMap":  {ErrNotFound},
	"Map":        {ErrNotFound},
	"Heads":      {ErrNotFound},
	"Refs":       {ErrNotFound, ErrInvalidMap},
	"Fields":     {},
	"LoadDiff":   {ErrInvalidMap},
	"NewMap":     {ErrInvalidMap},
	"EditMap": {
		ErrNotFound, ErrInvalidMap, ErrBrokenReference, ErrFormatVersionMismatch, ErrInvalidEdit, ErrElementNotFound, ErrIDTaken,
		ErrNothingChanged, ErrMapStable, ErrLinkExists, ErrElementChanged,
	},
	"PlanView": {
		ErrNotFound, ErrInvalidMap, ErrInvalidEdit, ErrElementNotFound, ErrIDTaken, ErrNothingChanged, ErrMapStable,
		ErrLinkExists, ErrElementChanged,
	},
	"Values": {ErrNotFound, ErrInvalidMap},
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

// DeleteMap убирает карту slug проекта в транзакции вызывающего: карту встроенного проекта приложение берёт из образа
// заново. Её нет — ничего.
func (t *Trusted) DeleteMap(ctx context.Context, projectID, slug string) error {
	return t.d.Maps.Delete(ctx, projectID, slug)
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

// Heads — slug, имя, статус, модальность и цель карт slugs проекта; модальность и цель — из паспорта снимка файла. Карт,
// которых нет в базе, в ответе нет.
func (t *Trusted) Heads(ctx context.Context, projectID string, slugs []string) ([]*Map, error) {
	maps, err := t.d.Maps.Heads(ctx, projectID, slugs)
	if err != nil {
		return nil, err
	}
	for _, m := range maps {
		p, err := t.d.Codec.Passport(m.Source)
		if err != nil {
			return nil, fmt.Errorf("map %s: %w", m.Slug, err)
		}
		m.Modality, m.Purpose = p.Modality, p.Purpose
	}
	return maps, nil
}

// Refs — адреса элементов карты slug проекта в базе по порядку файла.
func (t *Trusted) Refs(ctx context.Context, projectID, slug string) ([]string, error) {
	m, err := t.d.Maps.Get(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	els, err := t.d.Codec.Elements(m.Source, slug)
	if err != nil {
		return nil, err
	}
	return els.Refs, nil
}

// Fields — поля первого уровня элемента вида kind по схеме слоя: по ним сверяют поле, к которому пишут комментарий;
// вид без своего списка в map.yaml — nil.
func (t *Trusted) Fields(kind string) []string { return t.d.Codec.Fields(kind) }

// EditMap — действие над картой slug проекта из базы: элементы правки — по карте, итог — строгий разбор и ссылки внутри
// карты, перенос — чем карта отличается от собранной из журнала. Журнал с переносом и правкой объясняет карту после
// правки, иначе ErrInvalidMap. Только расчёт и проверки: в базу карту кладёт SaveMap.
func (t *Trusted) EditMap(ctx context.Context, in EditMapInput) (*Edited, error) {
	m, err := t.d.Maps.Get(ctx, in.ProjectID, in.Slug)
	if err != nil {
		return nil, err
	}
	cur, err := t.d.Codec.Elements(m.Source, in.Slug)
	if err != nil {
		return nil, err
	}
	items, err := plan(t.d.Codec, in, cur)
	if err != nil {
		return nil, err
	}
	source, err := t.d.Codec.Apply(m.Source, in.Slug, items)
	if err != nil {
		return nil, err
	}
	edited, err := t.PrepareMap(ctx, in.ProjectID, in.Slug, source)
	if err != nil {
		return nil, err
	}
	pull, err := explained(t.d.Codec, in, cur, items, source)
	if err != nil {
		return nil, err
	}
	return &Edited{Pull: pull, Items: items, Map: edited}, nil
}

// plan — элементы правки in на карте cur. Отмена разбора ставит карту на собранную из действующих правок без него с
// тем же переносом из файлов: так карта сходится с журналом, где разбор и его отмена карту не ведут.
func plan(codec MapCodec, in EditMapInput, cur Elements) ([]Item, error) {
	if len(in.Edit.Restore) == 0 {
		return Plan(in.Slug, cur, in.Taken, in.Edit)
	}
	base, err := codec.Rebuild(in.Slug, in.Journal)
	if err != nil {
		return nil, err
	}
	target, err := codec.Rebuild(in.Slug, slices.Concat(in.Edit.Restore, Transfer(in.Slug, base.Elements, cur)))
	if err != nil {
		return nil, err
	}
	return planRestore(in.Slug, cur, target.Elements)
}

// explained — перенос карты cur от собранной из журнала in; журнал с переносом и элементами правки объясняет карту
// source после правки, иначе ErrInvalidMap: такая правка разошлась бы с файлом правок.
func explained(codec MapCodec, in EditMapInput, cur Elements, items []Item, source []byte) ([]Item, error) {
	rebuilt, err := codec.Rebuild(in.Slug, in.Journal)
	if err != nil {
		return nil, err
	}
	pull := Transfer(in.Slug, rebuilt.Elements, cur)
	after, err := codec.Elements(source, in.Slug)
	if err != nil {
		return nil, err
	}
	again, err := codec.Rebuild(in.Slug, slices.Concat(in.Journal, pull, items))
	if err != nil {
		return nil, err
	}
	if !again.Elements.Explains(after) {
		return nil, fmt.Errorf("%w: the journal does not explain the edited map", ErrInvalidMap)
	}
	return pull, nil
}

// LoadDiff — что загрузка файла карты source сделает с картой slug в базе (base): перенос — чем source отличается от
// карты, собранной из элементов journal действующих правок журнала файлов, — и потери: удаления элементов и полей base,
// которых в source нет. Только расчёт, без базы.
func (t *Trusted) LoadDiff(_ context.Context, slug string, base, source []byte, journal []Item) (*LoadDiff, error) {
	rebuilt, err := t.d.Codec.Rebuild(slug, journal)
	if err != nil {
		return nil, err
	}
	file, err := t.d.Codec.Elements(source, slug)
	if err != nil {
		return nil, err
	}
	cur, err := t.d.Codec.Elements(base, slug)
	if err != nil {
		return nil, err
	}
	losses := slices.DeleteFunc(Transfer(slug, cur, file), func(it Item) bool { return it.Op != OpRemove })
	return &LoadDiff{Transfer: Transfer(slug, rebuilt.Elements, file), Losses: losses}, nil
}

// PlanView — перенос из файлов, если журнал in.Journal карту в базе не объясняет, и элементы правки in.Edit на карте,
// какой её видел автор: собранной из элементов in.View и переноса — его значения в виде уже были. Карту в базе не
// меняет: правка, которая столкнётся, на неё не встаёт; Map итога пуст.
func (t *Trusted) PlanView(ctx context.Context, in EditMapInput) (*Edited, error) {
	m, err := t.d.Maps.Get(ctx, in.ProjectID, in.Slug)
	if err != nil {
		return nil, err
	}
	cur, err := t.d.Codec.Elements(m.Source, in.Slug)
	if err != nil {
		return nil, err
	}
	rebuilt, err := t.d.Codec.Rebuild(in.Slug, in.Journal)
	if err != nil {
		return nil, err
	}
	pull := Transfer(in.Slug, rebuilt.Elements, cur)
	view, err := t.d.Codec.Rebuild(in.Slug, slices.Concat(in.View, pull))
	if err != nil {
		return nil, err
	}
	items, err := Plan(in.Slug, view.Elements, in.Taken, in.Edit)
	if err != nil {
		return nil, err
	}
	return &Edited{Pull: pull, Items: items}, nil
}

// Values — значения мест элементов items на карте slug проекта сейчас: элемент или его поле, у перестановки дорожки —
// id соседа слева; nil — места на карте нет.
func (t *Trusted) Values(ctx context.Context, projectID, slug string, items []Item) ([]json.RawMessage, error) {
	m, err := t.d.Maps.Get(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	cur, err := t.d.Codec.Elements(m.Source, slug)
	if err != nil {
		return nil, err
	}
	out := make([]json.RawMessage, len(items))
	for i, it := range items {
		if v, _, err := placeValue(slug, cur, it); err == nil {
			out[i] = v
		}
	}
	return out, nil
}
