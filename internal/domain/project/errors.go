package project

import "errors"

var (
	ErrNotFound        = errors.New("project: not found")
	ErrInvalidOrg      = errors.New("project: invalid organization")
	ErrInvalidName     = errors.New("project: invalid name")
	ErrInvalidStrategy = errors.New("project: invalid strategy path")
	// ErrInvalidDescription — описание проекта длиннее предела или с недопустимым символом.
	ErrInvalidDescription = errors.New("project: invalid description")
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
	// ErrMergeRefused — помощник общей проверки не сливает прогон аудита: прогон, его границы или файл находок не
	// годятся.
	ErrMergeRefused = errors.New("project: findings merge refused")
	// ErrReadOnly — карта только для чтения: в неё не пишут.
	ErrReadOnly = errors.New("project: map is read-only")
	// ErrFilesChanged — файлы карты изменились или пропали мимо приложения: запись ждёт загрузки или перезаписи.
	ErrFilesChanged = errors.New("project: map files changed outside the application")
	// ErrStaleView — вид карты открыт до её последней загрузки.
	ErrStaleView = errors.New("project: map view older than the last load")
	// ErrBuiltInProject — организация — встроенного проекта приложения: его не подключают и не переносят.
	ErrBuiltInProject = errors.New("project: organization of the built-in project")
	// ErrProjectArchived — проект в архиве на этом устройстве: его карты только читают.
	ErrProjectArchived = errors.New("project: project is archived")
	// ErrBuiltInArchive — встроенный проект приходит с приложением: его не убирают в архив.
	ErrBuiltInArchive = errors.New("project: the built-in project is not archived")
)
