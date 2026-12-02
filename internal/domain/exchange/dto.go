package exchange

import "time"

// File — файл карты от корня форка: содержимое или его нет.
type File struct {
	Name   string
	Data   []byte
	Absent bool
}

// Finding — находка утилиты слоя по карте: правило, тяжесть (error, warning, info), текст и файл.
type Finding struct {
	Code     string
	Severity string
	Message  string
	File     string
}

// Stamp — отметка загрузки: кто и когда.
type Stamp struct {
	By string
	At time.Time
}

// Исход загрузки карты: загружена из файлов или уже в базе — «сборка» её не трогает.
const (
	OutcomeLoaded = "loaded"
	OutcomeInBase = "in-base"
)

// MapLoad — что загрузка сделала с картой: исход и находки утилиты слоя без ошибок.
type MapLoad struct {
	Slug     string
	Outcome  string
	Findings []Finding
}

// LoadReport — отчёт загрузки по картам форка в порядке перечня.
type LoadReport struct {
	Maps []MapLoad
}
