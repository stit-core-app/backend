package comment

import "context"

type ThreadRepository interface {
	// Replace заменяет ветки карты slug проекта ветками threads в транзакции вызывающего: прежние, и удалённые, уходят.
	// Нет проекта — ErrNotFound.
	Replace(ctx context.Context, projectID, slug string, threads []*Thread) error
	// List — ветки карты slug проекта, и удалённые, по номеру.
	List(ctx context.Context, projectID, slug string) ([]*Thread, error)
	// Insert кладёт новую ветку t в транзакции вызывающего и ставит ей ID и время. Нет проекта — ErrNotFound.
	Insert(ctx context.Context, t *Thread) error
	// Update пишет состояние, отметки и записи ветки t, если её версия в базе — t.Version, и поднимает версию.
	Update(ctx context.Context, t *Thread) error
	// Request — ключ запроса requestID карты slug проекта; ключа нет — nil.
	Request(ctx context.Context, projectID, slug, requestID string) (*Request, error)
	// RecordRequest запоминает ключ запроса r при ветке, которую он начал или дописал.
	RecordRequest(ctx context.Context, r Request) error
}

// ThreadsCodec — файл комментариев карты: map.comments.yaml.
type ThreadsCodec interface {
	// Parse — строгий разбор по схеме общего контекста: лишний ключ, чужой тип или не файл комментариев —
	// ErrInvalidThread, другой номер формата — ErrFormatVersionMismatch.
	Parse(data []byte) (Document, error)
	// Format — файл комментариев doc в виде писателя файлов слоя.
	Format(doc Document) ([]byte, error)
}
