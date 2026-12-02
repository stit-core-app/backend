package xpm

import "regexp"

// FormatVersion — номер формата файла карты (xpm в map.yaml), который знает приложение.
const FormatVersion = 4

// maxSlugLen — предел имени папки карты; его же держит папка карты домена project.
const maxSlugLen = 100

// slugPattern — папка карты в docs/xpm, как её называет утилита слоя; idPattern — id части карты по схеме слоя.
var (
	slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	idPattern   = regexp.MustCompile(`^[0-9A-Za-zА-Яа-яЁё][0-9A-Za-zА-Яа-яЁё._-]*$`)
)

// nodeTypes — виды узла: от вида зависит адрес узла.
var nodeTypes = []string{"point", "trigger", "event"}

// mapStatuses — статус карты в паспорте.
var mapStatuses = []string{"draft", "stable"}
