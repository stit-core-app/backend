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

// Folder — папка карты в базе: доступ, состояние файлов на загрузке и отметка загрузки.
type Folder struct {
	Slug           string
	Access         string
	ReadOnlyReason string
	Sync           string
	Loaded         *Stamp
}

// Map — карта в базе: снимок файла map.yaml, имя и статус из паспорта, порядок списков файла и файл деревом для JSON.
type Map struct {
	Name   string
	Status string
	Source []byte
	Order  Order
	Tree   map[string]any
}

// Order — id частей каждого списка карты по порядку файла.
type Order struct {
	Stages    []string
	Channels  []string
	Nodes     []string
	Zones     []string
	Corridors []string
}

// Journal — журнал правок карты: версия, неразобранные правки и элементы, которые они держат.
type Journal struct {
	Version int
	Pending []Change
	Locked  []string
}

// JournalHead — журнал карты без правок: версия, время последней правки строкой как в файле и её автор (правок нет —
// пусто) и число неразобранных правок.
type JournalHead struct {
	Version int
	At      string
	By      string
	Pending int
}

// Change — неразобранная правка: номер, время строкой как в файле, автор, действие, статус и адреса элементов.
type Change struct {
	N      int
	At     string
	By     string
	Action string
	State  string
	Refs   []string
}

// MapSummary — карта проекта в перечне: адрес, имя, статус, версия и папка.
// MapHead — имя и статус карты из паспорта, без снимка файла.
type MapHead struct {
	Name   string
	Status string
}

type MapSummary struct {
	Slug    string
	Name    string
	Status  string
	Version int
	Folder  Folder
}

// Edit — последняя правка карты: время строкой как в файле и автор.
type Edit struct {
	At string
	By string
}

// MapCard — карта в перечне карт: сводка, последняя правка (правок нет — nil) и число неразобранных правок.
type MapCard struct {
	Summary MapSummary
	Last    *Edit
	Pending int
}

// MapView — карта целиком: перечень, снимок файла и он же деревом для JSON, порядок списков, неразобранные правки и
// занятые элементы.
type MapView struct {
	Summary MapSummary
	Source  []byte
	Tree    map[string]any
	Order   Order
	Pending []Change
	Locked  []string
}
