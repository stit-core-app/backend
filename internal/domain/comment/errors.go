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
	// ErrThreadNotFound — ветки с таким номером в карте нет или она удалена.
	ErrThreadNotFound = errors.New("comment: thread not found")
	// ErrInvalidPost — запись или ветка не по схеме общего контекста: пустой текст или подпись, адрес или поле не по
	// образцу, состояние не из двух.
	ErrInvalidPost = errors.New("comment: invalid post")
	// ErrAlreadyResolved — ветку решают, а она уже решена.
	ErrAlreadyResolved = errors.New("comment: thread already resolved")
	// ErrNotResolved — ветку открывают снова, а она не решена.
	ErrNotResolved = errors.New("comment: thread not resolved")
	// ErrRequestReused — ключ запроса уже записан с записью другого тела: повтор шлёт то же тело.
	ErrRequestReused = errors.New("comment: request id reused for another post")
	// ErrRestoreUnavailable — удалённую ветку не вернуть: загрузка карты из файлов заменила ветки, её в базе нет.
	ErrRestoreUnavailable = errors.New("comment: deleted thread is gone")
)
