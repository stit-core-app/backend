package journal

import "errors"

var (
	ErrNotFound = errors.New("journal: not found")
	// ErrInvalidJournal — файл правок не по схеме общего контекста: лишний ключ, чужой тип, нет обязательного, номера
	// не по порядку с 1, разбор не той правкой или адрес другой карты.
	ErrInvalidJournal = errors.New("journal: invalid changes file")
	// ErrFormatVersionMismatch — номер формата общего контекста в файле правок не тот, что знает приложение.
	ErrFormatVersionMismatch = errors.New("journal: context format unknown to the application")
	// ErrVersionAhead — версия, которую видел автор правки, больше версии журнала: такого вида не было.
	ErrVersionAhead = errors.New("journal: expected version ahead of the journal")
	// ErrChangeNotFound — правки с таким номером в журнале нет.
	ErrChangeNotFound = errors.New("journal: change not found")
	// ErrAlreadyDecided — правку уже разобрали.
	ErrAlreadyDecided = errors.New("journal: change already decided")
	// ErrNotPending — правка не столкновение: разбирать нечего.
	ErrNotPending = errors.New("journal: change is not a pending collision")
	// ErrLocked — элемент правки — в неразобранной правке: его меняет только её разбор.
	ErrLocked = errors.New("journal: element of a pending change")
	// ErrInvalidChange — правка не по схеме общего контекста: без элементов, элемент не по виду правки, подпись или время
	// не по образцу.
	ErrInvalidChange = errors.New("journal: invalid change")
	// ErrRequestReused — ключ запроса уже записан с правкой другого тела: повтор шлёт то же тело.
	ErrRequestReused = errors.New("journal: request id reused for another change")
)
