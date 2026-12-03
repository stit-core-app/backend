package journal

import (
	"encoding/json"
	"regexp"
)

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

// Действия разбора правки агента: confirm подтверждает её, reject возвращает её элементы к before.
const (
	ActionConfirm = "confirm"
	ActionReject  = "reject"
)

// ActionPull — перенос из файлов: правка без статуса, подпись и время — из отметки загрузки.
const ActionPull = "pull"

// ActionUndo — отмена своей последней правки человеком, в том числе разбора.
const ActionUndo = "undo"

// agentAuthor — подпись правок агента: из допущения разбирают только их.
const agentAuthor = "агент"

// Виды элемента правки.
const (
	OpAdd    = "добавление"
	OpChange = "изменение"
	OpRemove = "удаление"
	OpMove   = "перестановка"
)

// Образцы схемы общего контекста: дата и время по RFC 3339 с поясом (календарь сверяет time.Parse), slug действия,
// адрес элемента, поле первого уровня и папка карты, как её называет утилита слоя.
var (
	atPattern     = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])-(0[1-9]|[12][0-9]|3[01])T([01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9](\.[0-9]+)?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)
	actionPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	refPattern    = regexp.MustCompile(`^[a-z]+:[a-z][a-z0-9-]*(:\S+)?$`)
	fieldPattern  = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	slugPattern   = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
)

// validItem — элемент правки по схеме общего контекста, кроме адреса (его сверяет проверка правки): поле по образцу,
// значения — JSON; у добавления — только значение после, у удаления — только до, у изменения — оба, у перестановки — с
// обеих сторон id соседа слева строкой или null.
func validItem(it Item) bool {
	before, after := it.Before != nil, it.After != nil
	if it.Field != "" && !fieldPattern.MatchString(it.Field) ||
		before && !json.Valid(it.Before) || after && !json.Valid(it.After) {
		return false
	}
	switch it.Op {
	case OpAdd:
		return !before && after
	case OpRemove:
		return before && !after
	case OpChange:
		return before && after
	case OpMove:
		return neighbour(it.Before) && neighbour(it.After)
	}
	return false
}

// neighbour — сосед слева у перестановки: непустой id строкой или null — первое место.
func neighbour(v json.RawMessage) bool {
	var id *string
	return json.Unmarshal(v, &id) == nil && (id == nil || *id != "")
}
