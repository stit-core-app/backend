package finding

import "time"

// FormatVersion — номер формата файлов общего контекста (context в map.findings.yaml), который знает приложение.
const FormatVersion = 1

// Состояния находки: открытая ждёт ответа, «править» — нужна правка, «принята» и «ложная» — решения с причиной.
const (
	StateOpen     = "открыта"
	StateFix      = "править"
	StateAccepted = "принята"
	StateFalse    = "ложная"
)

// Тяжесть находки словом канона.
const (
	SeverityError   = "ошибка"
	SeverityWarning = "предупреждение"
	SeverityHint    = "подсказка"
)

// Аудит и луч решения по машинной находке утилиты слоя.
const (
	UtilityAudit = "xpm.py"
	CheckLens    = "check"
)

// Key — ключ находки в пределах карты: правило, адрес элемента и поле; поля нет — пусто.
type Key struct {
	Code  string
	Ref   string
	Field string
}

// Decision — ответ на находку: подпись, время строкой с поясом, как в файле, и причина; причины нет — пусто.
type Decision struct {
	By  string
	At  string
	Why string
}

// Finding — находка карты: аудит и луч, тяжесть словом канона, тексты, время прогона строкой, как пришло, состояние и
// ответ — у отвеченной. InFile — запись файла находок; false — метка «Нужна правка» машинной находки, только в базе.
type Finding struct {
	Key
	Audit      string
	Lens       string
	Severity   string
	Title      string
	Risk       string
	Suggestion string
	Evidence   string
	At         string
	State      string
	Decided    *Decision
	InFile     bool
}

// Machine — решение по машинной находке утилиты слоя, а не находка смыслового аудита.
func (f Finding) Machine() bool { return f.Audit == UtilityAudit }

// Settled — «принята» или «ложная»: прогон аудита их не поднимает.
func (f Finding) Settled() bool { return f.State == StateAccepted || f.State == StateFalse }

// Run — последний прогон аудита по лучу: время строкой, как пришло.
type Run struct {
	Audit string
	Lens  string
	At    string
}

// MapFindings — находки карты: записи файла по его порядку, метки — за ними; прогоны аудита по аудиту и лучу.
type MapFindings struct {
	Findings []Finding
	Runs     []Run
}

// CheckItem — находка проверки карты утилитой слоя: ключ, тяжесть словом канона и строка утилиты.
type CheckItem struct {
	Key
	Severity string
	Title    string
}

// Check — итог проверки карты утилитой слоя: счётчик записей папки, на котором проверены её файлы, время проверки и
// находки по порядку утилиты.
type Check struct {
	Revision  int
	CheckedAt time.Time
	Items     []CheckItem
}

// Document — файл находок карты: адрес карты и записи по порядку файла.
type Document struct {
	MapRef   string
	Findings []Finding
}
