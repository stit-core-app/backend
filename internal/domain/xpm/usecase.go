package xpm

import "context"

type MapRepository interface {
	// Save пишет карту slug проекта — новую или поверх прежней — и проставляет ей ID и время.
	Save(ctx context.Context, m *Map) error
	Get(ctx context.Context, projectID, slug string) (*Map, error)
}

// MapCodec — файл карты слоя: map.yaml.
type MapCodec interface {
	// Parse — строгий разбор map.yaml по схеме слоя: лишний ключ или чужой тип — ErrInvalidMap, другой номер формата —
	// ErrFormatVersionMismatch.
	Parse(data []byte) (MapDocument, error)
}
