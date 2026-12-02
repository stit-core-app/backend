package journal

import "regexp"

// FormatVersion — номер формата файлов общего контекста (context в map.changes.yaml), который знает приложение.
const FormatVersion = 1

// maxSlugLen — предел имени папки карты; его же держат папка карты домена project и карта домена xpm.
const maxSlugLen = 100

// Статусы правки: неразобранная — допущение или столкновение, разобранная — подтверждено или отклонено.
const (
	StateAssumed   = "допущение"
	StateCollision = "столкновение"
	StateConfirmed = "подтверждено"
	StateRejected  = "отклонено"
)

// Образцы схемы общего контекста: дата и время по RFC 3339 с поясом (календарь сверяет time.Parse), slug действия,
// адрес элемента и папка карты, как её называет утилита слоя.
var (
	atPattern     = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])-(0[1-9]|[12][0-9]|3[01])T([01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9](\.[0-9]+)?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)
	actionPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	refPattern    = regexp.MustCompile(`^[a-z]+:[a-z][a-z0-9-]*(:\S+)?$`)
	slugPattern   = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
)
