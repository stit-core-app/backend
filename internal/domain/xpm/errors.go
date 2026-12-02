package xpm

import "errors"

var (
	ErrNotFound = errors.New("xpm: not found")
	// ErrInvalidMap — файл карты не по схеме слоя: лишний ключ, чужой тип, нет обязательного или повтор id.
	ErrInvalidMap = errors.New("xpm: invalid map")
	// ErrBrokenReference — часть карты ссылается на дорожку, ряд, узел или канал, которых в карте нет.
	ErrBrokenReference = errors.New("xpm: broken reference inside the map")
	// ErrFormatVersionMismatch — номер формата в файле карты не тот, что знает приложение.
	ErrFormatVersionMismatch = errors.New("xpm: map format unknown to the application")
)
