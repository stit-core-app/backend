package layertool

import "errors"

var (
	// ErrFormatVersionMismatch — схемы слоя в форке другого номера формата или с отпечатком, которого утилита образа
	// не знает: правила слоя в стратегии новее приложения или изменены.
	ErrFormatVersionMismatch = errors.New("layertool: layer format of the strategy is unknown to the utility")
	// ErrLayerCheckFailed — у карты находки error или она не проходит схему: код 1 утилиты.
	ErrLayerCheckFailed = errors.New("layertool: map check failed")
	// ErrLayerUtilityFailed — утилита не отработала: код 2, сигнал, таймаут, вывод сверх предела или не список находок.
	ErrLayerUtilityFailed = errors.New("layertool: layer utility failed")
	// ErrOutsideProjects — форк или его файл с переходами по ссылкам — вне папки проектов или своего форка.
	ErrOutsideProjects = errors.New("layertool: path outside the projects directory")
	// ErrInvalidSlug — имя папки карты не slug утилиты.
	ErrInvalidSlug = errors.New("layertool: invalid map slug")
)
