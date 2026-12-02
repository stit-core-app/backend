package journal

import "context"

type JournalRepository interface {
	// Save пишет журнал карты — новый или поверх прежнего, с правками целиком — в транзакции вызывающего и проставляет
	// ему ID и время.
	Save(ctx context.Context, j *Journal) error
	Get(ctx context.Context, projectID, slug string) (*Journal, error)
	// Heads — журналы карт slugs проекта без правок по slug; неразобранные — правки в состояниях pending. Журналов,
	// которых нет в базе, в ответе нет.
	Heads(ctx context.Context, projectID string, slugs, pending []string) (map[string]Head, error)
}

// JournalCodec — файл правок карты: map.changes.yaml.
type JournalCodec interface {
	// Parse — строгий разбор по схеме общего контекста: лишний ключ, чужой тип или не файл правок — ErrInvalidJournal,
	// другой номер формата — ErrFormatVersionMismatch.
	Parse(data []byte) (Document, error)
	// Append — файл правок карты mapRef с правками changes в конце: прежний текст остаётся байт в байт, когда список
	// правок — последний ключ файла, иначе файл переписывается в виде писателя файлов слоя; source nil — файла нет.
	// Файл не по схеме — ошибки Parse.
	Append(source []byte, mapRef string, changes []Change) ([]byte, error)
}
