package journal

import "errors"

var (
	ErrNotFound = errors.New("journal: not found")
	// ErrInvalidJournal — файл правок не по схеме общего контекста: лишний ключ, чужой тип, нет обязательного, номера
	// не по порядку с 1, разбор не той правкой или адрес другой карты.
	ErrInvalidJournal = errors.New("journal: invalid changes file")
	// ErrFormatVersionMismatch — номер формата общего контекста в файле правок не тот, что знает приложение.
	ErrFormatVersionMismatch = errors.New("journal: context format unknown to the application")
	// ErrStale — журнал ушёл вперёд от версии, которую видел автор правки: вид устарел.
	ErrStale = errors.New("journal: stale version")
	// ErrLocked — элемент правки — в неразобранной правке: его меняет только её разбор.
	ErrLocked = errors.New("journal: element of a pending change")
	// ErrInvalidChange — правка не по схеме общего контекста: без элементов, элемент не по виду правки, подпись или время
	// не по образцу.
	ErrInvalidChange = errors.New("journal: invalid change")
	// ErrRequestReused — ключ запроса уже записан с правкой другого тела: повтор шлёт то же тело.
	ErrRequestReused = errors.New("journal: request id reused for another change")
)
