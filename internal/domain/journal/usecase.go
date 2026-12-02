package journal

import "context"

type JournalRepository interface {
	// Save пишет журнал карты — новый или поверх прежнего, с правками целиком — в транзакции вызывающего и проставляет
	// ему ID и время.
	Save(ctx context.Context, j *Journal) error
	Get(ctx context.Context, projectID, slug string) (*Journal, error)
	// Versions — версии журналов карт slugs проекта по slug, без правок; журналов, которых нет в базе, в ответе нет.
	Versions(ctx context.Context, projectID string, slugs []string) (map[string]int, error)
}

// JournalCodec — файл правок карты: map.changes.yaml.
type JournalCodec interface {
	// Parse — строгий разбор по схеме общего контекста: лишний ключ, чужой тип или не файл правок — ErrInvalidJournal,
	// другой номер формата — ErrFormatVersionMismatch.
	Parse(data []byte) (Document, error)
}
