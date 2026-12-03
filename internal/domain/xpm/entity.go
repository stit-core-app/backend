package xpm

import (
	"slices"
	"time"
)

// Map — карта процесса-опыта проекта: снимок файла map.yaml как есть, имя и статус из паспорта и порядок списков из
// файла. Адрес карты — xpm:map:<slug>. Tree — файл деревом для JSON: его даёт только чтение карты (Trusted.Map);
// модальность и цель из паспорта снимка даёт только перечень (Trusted.Heads), цели в паспорте может не быть.
type Map struct {
	ID        string
	ProjectID string
	Slug      string
	Name      string
	Status    string
	Modality  string
	Purpose   string
	Source    []byte
	Order     ListOrder
	Tree      map[string]any
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Passport — модальность и цель картирования из паспорта map.yaml; цели нет — пустая строка.
type Passport struct {
	Modality string
	Purpose  string
}

// ListOrder — id частей каждого списка карты по порядку файла, кроме дорожек: их порядок смысловой.
type ListOrder struct {
	Stages    []string
	Channels  []string
	Nodes     []string
	Zones     []string
	Corridors []string
}

// Part — часть карты с адресом: вид и адрес по канону слоёв методов, xpm:<вид>:<карта>/<id>.
type Part struct {
	Kind string
	Ref  string
}

// NewMap — карта slug проекта из разобранного файла: имя папки — slug утилиты, документ — по схеме и со ссылками
// внутри карты; исходник хранится своей копией.
func NewMap(projectID, slug string, doc MapDocument, source []byte) (*Map, error) {
	if len(slug) > maxSlugLen || !slugPattern.MatchString(slug) {
		return nil, ErrInvalidMap
	}
	if err := doc.Validate(); err != nil {
		return nil, err
	}
	return &Map{
		ProjectID: projectID, Slug: slug, Name: doc.Name, Status: doc.Status, Source: slices.Clone(source), Order: doc.Order(),
	}, nil
}

// Ref — адрес карты целиком.
func (m *Map) Ref() string { return "xpm:map:" + m.Slug }
