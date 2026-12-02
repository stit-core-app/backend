package project

import "errors"

var (
	ErrNotFound        = errors.New("project: not found")
	ErrInvalidOrg      = errors.New("project: invalid organization")
	ErrInvalidName     = errors.New("project: invalid name")
	ErrInvalidStrategy = errors.New("project: invalid strategy path")
	// ErrOutsideProjects — путь к форку с переходами по ссылкам — вне папки проектов или сама она.
	ErrOutsideProjects = errors.New("project: strategy outside the projects directory")
	// ErrStrategyNotFound — по пути нет папки или в ней нет схем слоя: это не форк стратегии.
	ErrStrategyNotFound = errors.New("project: no strategy fork at the path")
	// ErrFormatVersionMismatch — схемы слоя форка другого номера формата или правлены: правила слоя в стратегии новее
	// утилиты образа или другие.
	ErrFormatVersionMismatch = errors.New("project: layer format of the strategy is unknown to the utility")
	// ErrStrategyUnavailable — папка проектов не задана или форк не читается.
	ErrStrategyUnavailable = errors.New("project: strategy unavailable")
	// ErrStrategyTaken — форк по этому пути держит проект другой организации.
	ErrStrategyTaken    = errors.New("project: strategy taken by another project")
	ErrConcurrentUpdate = errors.New("project: concurrent update")
	// ErrInvalidMapFolder — папка карты не по образцу slug, доступ без причины или исход обмена неизвестен.
	ErrInvalidMapFolder = errors.New("project: invalid map folder")
	// ErrUnreadableMapFile — файл карты — ссылка, не обычный файл или больше предела.
	ErrUnreadableMapFile = errors.New("project: unreadable map file")
	// ErrLayerCheckFailed — утилита слоя нашла в карте ошибки.
	ErrLayerCheckFailed = errors.New("project: layer check found errors in the map")
	// ErrLayerUtilityFailed — утилита слоя не отработала: сбой, таймаут или вывод не по контракту.
	ErrLayerUtilityFailed = errors.New("project: layer utility failed")
)
