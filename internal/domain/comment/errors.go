package comment

import "errors"

var (
	// ErrNotFound — проекта ветки нет в базе.
	ErrNotFound = errors.New("comment: not found")
	// ErrInvalidThread — ветка файла комментариев не по схеме общего контекста: лишний ключ, чужой тип, нет
	// обязательного, номер повторяется, записи не по времени, решённая без отметки или адрес другой карты.
	ErrInvalidThread = errors.New("comment: invalid comments file")
	// ErrFormatVersionMismatch — номер формата общего контекста в файле комментариев не тот, что знает приложение.
	ErrFormatVersionMismatch = errors.New("comment: context format unknown to the application")
)
