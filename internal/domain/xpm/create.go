package xpm

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// maxSlugName — предел адреса новой карты из названия, как у xpm.py new.
const maxSlugName = 48

// defaultActor — первая дорожка новой карты, когда окно её не называет: как у xpm.py new.
const defaultActor = "Потребитель"

// NewSlug — адрес новой карты из названия name, как у xpm.py new: транслит в kebab-case до maxSlugName знаков по границе
// слова; занятый (taken — адреса карт проекта в базе и в файлах) — с суффиксом -2, -3. Из названия адрес не выходит —
// пусто.
func NewSlug(name string, taken []string) string {
	base := strings.ReplaceAll(latinCut(name, maxSlugName), "_", "-")
	if base == "" {
		return ""
	}
	slug := base
	for k := 2; slices.Contains(taken, slug); k++ {
		slug = base + "-" + strconv.Itoa(k)
	}
	return slug
}

// NewMap — новая карта проекта по окну «Добавить карту»: адрес — NewSlug мимо занятых taken, документ — паспорт со
// статусом draft, первая дорожка-актор (без названия — «Потребитель») и пустые узлы по схеме слоя, как у xpm.py new;
// элементы первой правки журнала — карта целиком, с пустой карты. Из названия не выходит адрес или карта не по схеме —
// ErrInvalidMap. Только расчёт и проверки: в базу карту кладёт SaveMap.
func (t *Trusted) NewMap(ctx context.Context, projectID string, taken []string, in NewMapInput) (*Created, error) {
	slug := NewSlug(in.Name, taken)
	if slug == "" {
		return nil, fmt.Errorf("%w: no address in the name %q", ErrInvalidMap, in.Name)
	}
	in.Actor = cmp.Or(strings.TrimSpace(in.Actor), defaultActor)
	source, err := t.d.Codec.New(in, cmp.Or(latin(in.Actor), "actor"))
	if err != nil {
		return nil, err
	}
	m, err := t.PrepareMap(ctx, projectID, slug, source)
	if err != nil {
		return nil, err
	}
	cur, err := t.d.Codec.Elements(m.Source, slug)
	if err != nil {
		return nil, err
	}
	return &Created{Slug: slug, Items: Transfer(slug, Elements{}, cur), Map: m}, nil
}
