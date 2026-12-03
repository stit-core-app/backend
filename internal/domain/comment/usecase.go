package comment

import "context"

type ThreadRepository interface {
	// Replace заменяет ветки карты slug проекта ветками threads в транзакции вызывающего: прежние, и удалённые, уходят.
	// Нет проекта — ErrNotFound.
	Replace(ctx context.Context, projectID, slug string, threads []*Thread) error
	// List — ветки карты slug проекта, и удалённые, по номеру.
	List(ctx context.Context, projectID, slug string) ([]*Thread, error)
}

// ThreadsCodec — файл комментариев карты: map.comments.yaml.
type ThreadsCodec interface {
	// Parse — строгий разбор по схеме общего контекста: лишний ключ, чужой тип или не файл комментариев —
	// ErrInvalidThread, другой номер формата — ErrFormatVersionMismatch.
	Parse(data []byte) (Document, error)
}
