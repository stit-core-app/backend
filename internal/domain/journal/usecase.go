package journal

import "context"

type JournalRepository interface {
	// Save пишет журнал карты — новый или поверх прежнего, с правками целиком — в транзакции вызывающего и проставляет
	// ему ID и время.
	Save(ctx context.Context, j *Journal) error
	Get(ctx context.Context, projectID, slug string) (*Journal, error)
	// GetForUpdate — журнал карты под замком строки до конца транзакции вызывающего.
	GetForUpdate(ctx context.Context, projectID, slug string) (*Journal, error)
	// Request — номер правки, записанной по ключу запроса requestID в журнал journalID, и отпечаток тела запроса
	// (пусто — ключ записан без него); нет такого — ErrNotFound.
	Request(ctx context.Context, journalID, requestID string) (int, string, error)
	// ProjectRequest — карта проекта, в журнал которой записан ключ запроса requestID, номер правки и отпечаток тела
	// запроса; нет такого — ErrNotFound.
	ProjectRequest(ctx context.Context, projectID, requestID string) (string, int, string, error)
	// Append дописывает правки changes и файл правок журнала в транзакции вызывающего; requestID — ключ запроса
	// последней из них, пусто — без ключа, hash — отпечаток тела запроса.
	Append(ctx context.Context, j *Journal, changes []Change, requestID, hash string) error
	// SetDecided пишет статус и разбор правки c журнала journalID в транзакции вызывающего.
	SetDecided(ctx context.Context, journalID string, c Change) error
	// Heads — журналы карт slugs проекта без правок по slug; неразобранные — правки в состояниях pending. Журналов,
	// которых нет в базе, в ответе нет.
	Heads(ctx context.Context, projectID string, slugs, pending []string) (map[string]Head, error)
	// Delete убирает журнал карты slug проекта с правками и ключами запросов в транзакции вызывающего; его нет — ничего.
	Delete(ctx context.Context, projectID, slug string) error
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
	// Decide — файл правок карты mapRef после разбора или его отмены: у правки decided — её статус и разбор, как в
	// журнале (разбора нет — ключа decided нет), правки changes — в конце.
	// Файл не по схеме — ошибки Parse.
	Decide(source []byte, mapRef string, decided Change, changes []Change) ([]byte, error)
}
