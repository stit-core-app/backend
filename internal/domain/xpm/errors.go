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
	// ErrInvalidEdit — действие не по виду: адрес не этой карты, поле адреса или статус карты, значение не объект.
	ErrInvalidEdit = errors.New("xpm: invalid edit")
	// ErrElementNotFound — элемента или поля правки в карте нет.
	ErrElementNotFound = errors.New("xpm: element not found")
	// ErrIDTaken — id нового элемента есть в карте или был в её журнале: id не переиспользуется.
	ErrIDTaken = errors.New("xpm: id taken")
	// ErrNothingChanged — правка не меняет карту: значение то же или поля и так нет.
	ErrNothingChanged = errors.New("xpm: the edit changes nothing")
	// ErrMapStable — карта устойчивая: её правят, когда вернут в работу.
	ErrMapStable = errors.New("xpm: map is stable")
	// ErrLinkExists — между этими узлами линия уже есть: между парой узлов линия одна.
	ErrLinkExists = errors.New("xpm: link exists")
	// ErrElementChanged — элемент отменяемой правки изменили после неё: отмена затёрла бы это изменение.
	ErrElementChanged = errors.New("xpm: element changed after the edit")
)
