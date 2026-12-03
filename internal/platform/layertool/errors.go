package layertool

import "errors"

var (
	// ErrFormatVersionMismatch — схемы слоя в форке нет, она другого номера формата или с отпечатком, которого утилита
	// образа не знает: схемы слоя в стратегии новее приложения или изменены.
	ErrFormatVersionMismatch = errors.New("layertool: layer format of the strategy is unknown to the utility")
	// ErrLayerCheckFailed — у карты находки error или она не проходит схему: код 1 утилиты.
	ErrLayerCheckFailed = errors.New("layertool: map check failed")
	// ErrLayerUtilityFailed — утилита не отработала: код 2, сигнал, таймаут, вывод сверх предела или не список находок.
	ErrLayerUtilityFailed = errors.New("layertool: layer utility failed")
	// ErrMergeRefused — помощник общей проверки не сливает прогон аудита: прогон, его границы или файл находок не
	// годятся; его слова — в тексте ошибки.
	ErrMergeRefused = errors.New("layertool: findings merge refused")
	// ErrOutsideProjects — форк с переходами по ссылкам — вне папки проектов или сама она.
	ErrOutsideProjects = errors.New("layertool: path outside the projects directory")
	// ErrForkFile — файл форка, который читает проверка, — ссылка, не обычный файл, сверх предела или подменён при
	// чтении.
	ErrForkFile = errors.New("layertool: fork file is a link, not a regular file or over the limit")
	// ErrFileChanged — файл форка изменился или пропал после сверки, по которой его пишут.
	ErrFileChanged = errors.New("layertool: fork file changed since it was compared")
	// ErrInvalidSlug — имя папки карты не slug утилиты.
	ErrInvalidSlug = errors.New("layertool: invalid map slug")
	// ErrForkReadOnly — в папку форка приложению не писать: нет прав на запись или диск только для чтения.
	ErrForkReadOnly = errors.New("layertool: fork folder is read-only")
)
