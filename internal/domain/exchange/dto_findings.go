package exchange

import "time"

// Род находки: смысловой аудит или проверка карты утилитой слоя.
const (
	FindingAudit = "audit"
	FindingCheck = "check"
)

// ClosingAnswer — находку закрывает ответ человека.
const ClosingAnswer = "answer"

// Ответы на находку — её состояния.
const (
	FindingOpen     = "открыта"
	FindingFix      = "править"
	FindingAccepted = "принята"
	FindingFalse    = "ложная"
)

// FindingKey — ключ находки в пределах карты: правило, адрес элемента и поле; поля нет — пусто.
type FindingKey struct {
	Code  string
	Ref   string
	Field string
}

// FindingDecision — ответ на находку: подпись, время строкой с поясом и причина (пусто — нет).
type FindingDecision struct {
	By  string
	At  string
	Why string
}

// MapFinding — находка карты в базе: аудит и луч, тяжесть словом канона, тексты, время прогона строкой, состояние и
// ответ. Machine — решение по машинной находке утилиты слоя; InFile — запись файла находок, false — метка «Нужна
// правка» машинной находки, только в базе.
type MapFinding struct {
	FindingKey
	Audit      string
	Lens       string
	Severity   string
	Title      string
	Risk       string
	Suggestion string
	Evidence   string
	At         string
	State      string
	Decided    *FindingDecision
	Machine    bool
	InFile     bool
}

// FindingRun — последний прогон аудита по лучу: время строкой, как пришло.
type FindingRun struct {
	Audit string
	Lens  string
	At    string
}

// MapFindings — находки карты в базе: записи файла по его порядку, метки — за ними; прогоны аудита.
type MapFindings struct {
	Findings []MapFinding
	Runs     []FindingRun
}

// MergedFindings — прогон аудита, слитый с файлом находок помощником общей проверки: новый файл (nil — записей не
// осталось) и ключи по спискам помощника — добавленные, обновлённые, убранные, только в отчёт, с занятым ключом, у
// элемента соседней карты и решения, убранные вместе с элементом.
type MergedFindings struct {
	File     []byte
	Added    []FindingKey
	Updated  []FindingKey
	Removed  []FindingKey
	Report   []FindingKey
	Taken    []FindingKey
	Neighbor []FindingKey
	Lost     []FindingKey
}

// SyncFindingsInput — прогон аудита Audit по карте slug проекта: лучи, которые прошли карту, границы Refs (nil — вся
// карта), время прогона, отметка загрузки, после которой агент открыл карту (nil — загрузки не было), и находки.
type SyncFindingsInput struct {
	ProjectID string
	Slug      string
	Audit     string
	Lenses    []string
	Refs      []string
	At        string
	Seen      *time.Time
	Findings  []RunFinding
}

// RunFinding — находка прогона аудита: ключ, луч, тяжесть словом канона и тексты.
type RunFinding struct {
	FindingKey
	Lens       string
	Severity   string
	Title      string
	Risk       string
	Suggestion string
	Evidence   string
}

// FindingsSync — что прогон сделал с находками карты, ключами по спискам: Kept — «принята» и «ложная», которые прогон
// дал снова, с состоянием и ответом; Lost — решения, убранные вместе с элементом; Taken — ключ занят находкой другого
// аудита, луча вне прогона или решением по машинной; Neighbor — у элемента соседней карты; Report — элемента в карте
// нет.
type FindingsSync struct {
	Added    []FindingKey
	Updated  []FindingKey
	Removed  []FindingKey
	Kept     []FindingItem
	Lost     []FindingKey
	Taken    []FindingKey
	Neighbor []FindingKey
	Report   []FindingKey
}

// AnswerFindingInput — ответ человека на находку карты slug проекта по ключу: новое состояние, причина (пусто — нет) и
// отметка загрузки, после которой открыта карта (nil — загрузки не было).
type AnswerFindingInput struct {
	ProjectID string
	Slug      string
	FindingKey
	Answer string
	Why    string
	Seen   *time.Time
}

// FindingItem — находка списка: род и чем закрывается.
type FindingItem struct {
	MapFinding
	Kind    string
	Closing string
}

// FindingsView — находки карты для кабинета и агента: Open — сколько ждут ответа; Audits — прогоны аудита по лучам
// (пусто — смысловой аудит не запускали); находки по порядку списка.
type FindingsView struct {
	Open     int
	Audits   []FindingRun
	Findings []FindingItem
}
