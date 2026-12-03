package finding

import "context"

type FindingRepository interface {
	// List — находки карты slug проекта по порядку: записи файла, за ними метки; прогоны аудита по аудиту и лучу.
	List(ctx context.Context, projectID, slug string) (*MapFindings, error)
	// Replace заменяет находки карты slug проекта находками findings по их порядку в транзакции вызывающего. Нет
	// проекта — ErrNotFound.
	Replace(ctx context.Context, projectID, slug string, findings []Finding) error
	// Update пишет состояние, ответ и место находки f по её ключу в транзакции вызывающего.
	Update(ctx context.Context, projectID, slug string, f Finding) error
	// Delete убирает находку по ключу в транзакции вызывающего.
	Delete(ctx context.Context, projectID, slug string, key Key) error
	// Append дописывает находку f за последней находкой карты в транзакции вызывающего. Нет проекта — ErrNotFound.
	Append(ctx context.Context, projectID, slug string, f Finding) error
	// Check — итог последней проверки карты slug проекта; проверки не было — nil.
	Check(ctx context.Context, projectID, slug string) (*Check, error)
	// PutCheck запоминает итог проверки c, если его счётчик записей больше запомненного: true — запомнен. Нет проекта —
	// ErrNotFound.
	PutCheck(ctx context.Context, projectID, slug string, c Check) (bool, error)
	// DeleteCheck забывает итог проверки карты.
	DeleteCheck(ctx context.Context, projectID, slug string) error
	// PutRuns пишет прогоны аудита runs: прогон того же аудита и луча — с новым временем. Нет проекта — ErrNotFound.
	PutRuns(ctx context.Context, projectID, slug string, runs []Run) error
	// ReplaceRuns заменяет прогоны аудита карты прогонами runs. Нет проекта — ErrNotFound.
	ReplaceRuns(ctx context.Context, projectID, slug string, runs []Run) error
	// Untouched — у карты slug проекта в базе нет ни находок, ни прогонов аудита.
	Untouched(ctx context.Context, projectID, slug string) (bool, error)
}

// FindingsCodec — файл находок карты map.findings.yaml и прогон аудита для помощника слияния.
type FindingsCodec interface {
	// Parse — строгий разбор по схеме общего контекста: лишний ключ, чужой тип или не файл находок — ErrInvalidFile,
	// другой номер формата — ErrFormatVersionMismatch.
	Parse(data []byte) (Document, error)
	// Encode — файл находок карты mapRef с записями findings по порядку.
	Encode(mapRef string, findings []Finding) ([]byte, error)
	// EncodeRun — прогон in в форме run.json помощника слияния: у каждой находки — аудит и время прогона; Refs nil —
	// прогон по всей карте.
	EncodeRun(in RunInput) ([]byte, error)
}
