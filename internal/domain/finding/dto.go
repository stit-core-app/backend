package finding

// RunInput — прогон аудита карты: аудит — из пути запроса; лучи, которые прошли карту, — ответившие и неприменимые;
// границы Refs — прогон шёл только по этим элементам (nil — по всей карте); время — одно на прогон; находки.
type RunInput struct {
	Audit    string
	Lenses   []string
	Refs     []string
	At       string
	Findings []RunFinding
}

// RunFinding — находка прогона в форме записи канона: без аудита и времени — они у прогона, без состояния и ответа —
// их ставит слияние.
type RunFinding struct {
	Key
	Lens       string
	Severity   string
	Title      string
	Risk       string
	Suggestion string
	Evidence   string
}

// AnswerInput — ответ на находку карты slug проекта по ключу: новое состояние, причина (пусто — нет), подпись и время
// ответа строкой; Acts — правила утилиты слоя с признаком act: их находки закрывает действие, а не ответ.
type AnswerInput struct {
	ProjectID string
	Slug      string
	Key
	State string
	Why   string
	By    string
	At    string
	Acts  []string
}
