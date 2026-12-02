package journal

import "errors"

var (
	ErrNotFound = errors.New("journal: not found")
	// ErrInvalidJournal — файл правок не по схеме общего контекста: лишний ключ, чужой тип, нет обязательного, номера
	// не по порядку с 1, разбор не той правкой или адрес другой карты.
	ErrInvalidJournal = errors.New("journal: invalid changes file")
	// ErrFormatVersionMismatch — номер формата общего контекста в файле правок не тот, что знает приложение.
	ErrFormatVersionMismatch = errors.New("journal: context format unknown to the application")
)
