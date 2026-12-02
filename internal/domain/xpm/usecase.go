package xpm

import "context"

type MapRepository interface {
	// Save пишет карту slug проекта — новую или поверх прежней — и проставляет ей ID и время.
	Save(ctx context.Context, m *Map) error
	Get(ctx context.Context, projectID, slug string) (*Map, error)
	// Heads — slug, имя и статус карт slugs проекта без снимков файлов, по адресу; карт, которых нет в базе, в ответе нет.
	Heads(ctx context.Context, projectID string, slugs []string) ([]*Map, error)
}

// MapCodec — файл карты слоя: map.yaml.
type MapCodec interface {
	// Parse — строгий разбор map.yaml по схеме слоя: лишний ключ или чужой тип — ErrInvalidMap, другой номер формата —
	// ErrFormatVersionMismatch.
	Parse(data []byte) (MapDocument, error)
	// Tree — map.yaml деревом для JSON по схеме слоя: псевдонимы и слияние раскрыты, ключи объектов — строки.
	Tree(data []byte) (map[string]any, error)
}
