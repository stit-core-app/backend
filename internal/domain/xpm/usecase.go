package xpm

import "context"

type MapRepository interface {
	// Save пишет карту slug проекта — новую или поверх прежней — и проставляет ей ID и время.
	Save(ctx context.Context, m *Map) error
	Get(ctx context.Context, projectID, slug string) (*Map, error)
	// Heads — slug, имя, статус и снимок файла карт slugs проекта, по адресу; карт, которых нет в базе, в ответе нет.
	Heads(ctx context.Context, projectID string, slugs []string) ([]*Map, error)
	// Delete убирает карту slug проекта; её нет — ничего.
	Delete(ctx context.Context, projectID, slug string) error
}

// MapCodec — файл карты слоя: map.yaml.
type MapCodec interface {
	// Format — map.yaml в виде писателя файлов слоя: тот же текст после записи, разбора и новой записи. Карта не по
	// схеме — ошибки Parse.
	Format(data []byte) ([]byte, error)
	// Parse — строгий разбор map.yaml по схеме слоя: лишний ключ или чужой тип — ErrInvalidMap, другой номер формата —
	// ErrFormatVersionMismatch.
	Parse(data []byte) (MapDocument, error)
	// Tree — map.yaml деревом для JSON по схеме слоя: псевдонимы и слияние раскрыты, ключи объектов — строки.
	Tree(data []byte) (map[string]any, error)
	// Passport — модальность и цель из паспорта map.yaml; файл читается без проверок схемы: в базе он прошёл строгий
	// разбор.
	Passport(data []byte) (Passport, error)
	// Elements — карта slug по элементам с адресом: значения — JSON по схеме слоя; файл читается деревом YAML, без
	// проверок схемы. Не дерево YAML — ErrInvalidMap.
	Elements(data []byte, slug string) (Elements, error)
	// Fields — поля первого уровня элемента вида kind по схеме слоя, у карты — с линиями и легендой; вид без своего
	// списка в map.yaml — nil.
	Fields(kind string) []string
	// Rebuild — карта slug из элементов правок журнала по порядку, начиная с пустой: элемент, который не встаёт,
	// пропускается и считается.
	Rebuild(slug string, items []Item) (Rebuilt, error)
	// Apply — map.yaml карты slug после элементов правки по порядку, в виде писателя файлов слоя: комментарии и вид
	// неизменённых значений — на месте. Элемент, который не встаёт, — ErrInvalidMap.
	Apply(data []byte, slug string, items []Item) ([]byte, error)
	// New — map.yaml новой карты in в виде писателя файлов слоя, как у xpm.py new: паспорт со статусом draft без пустых
	// полей, первая дорожка-актор с id actorID и пустой список узлов. Карта не по схеме — ошибки Parse.
	New(in NewMapInput, actorID string) ([]byte, error)
}
