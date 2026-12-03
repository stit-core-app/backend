package http

import (
	"time"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
)

type ExchangeMapFindingsOutput struct {
	Body struct {
		Data ExchangeFindingsView `json:"data"`
	}
}

type ExchangeFindingsView struct {
	Open     int                      `json:"open"            doc:"Сколько находок ждут ответа: в состоянии «открыта», обоих родов"`
	Check    *ExchangeMapCheckView    `json:"check,omitempty" doc:"Итог проверки карты утилитой слоя; поля нет — проверка ещё не запускалась"`
	Audits   []ExchangeFindingRunView `json:"audits"          doc:"Последние прогоны смыслового аудита по лучам; пусто — аудит ещё не запускали"`
	Findings []ExchangeMapFindingView `json:"findings"        doc:"Находки по порядку списка: «открыта», «править», потом «принята» и «ложная»; внутри — ошибка, предупреждение, подсказка, проверка карты раньше аудита, дальше — порядок утилиты и файла находок"`
}

type ExchangeMapCheckView struct {
	CheckedAt time.Time `json:"checked_at" doc:"Когда карту проверили утилитой слоя"`
	Revision  int       `json:"revision"   doc:"Счётчик записей в карту, на котором проверены её файлы"`
}

type ExchangeFindingRunView struct {
	Audit string `json:"audit" doc:"Скилл аудита"`
	Lens  string `json:"lens"  doc:"Луч аудита"`
	At    string `json:"at"    doc:"Время последнего прогона по лучу строкой, как пришло, с поясом"`
}

type ExchangeFindingDecisionView struct {
	By  string `json:"by"            doc:"Подпись человека из настроек кабинета или «агент»"`
	At  string `json:"at"            doc:"Время ответа строкой с поясом"`
	Why string `json:"why,omitempty" doc:"Причина ответа; нет — поля нет"`
}

type ExchangeMapFindingView struct {
	Kind       string                       `json:"kind"                 doc:"Род: audit — смысловой аудит, check — проверка карты утилитой слоя"                                                                                                                                                                 enum:"audit,check"`
	Code       string                       `json:"code"                 doc:"Правило"`
	Ref        string                       `json:"ref"                  doc:"Адрес элемента; карта целиком — xpm:map:<карта>"`
	Field      string                       `json:"field,omitempty"      doc:"Поле элемента; находка об элементе целиком — поля нет"`
	Audit      string                       `json:"audit"                doc:"Скилл аудита; у проверки карты — xpm.py"`
	Lens       string                       `json:"lens"                 doc:"Луч аудита; у проверки карты — check"`
	Severity   string                       `json:"severity"             enum:"ошибка,предупреждение,подсказка"`
	Title      string                       `json:"title"                doc:"Суть находки; у проверки карты — строка утилиты целиком"`
	Risk       string                       `json:"risk,omitempty"       doc:"Чем грозит — только у аудита"`
	Suggestion string                       `json:"suggestion,omitempty" doc:"Как исправить — только у аудита"`
	Evidence   string                       `json:"evidence,omitempty"   doc:"На чём основана — только у аудита"`
	At         string                       `json:"at"                   doc:"Время прогона строкой, как в файле находок"`
	State      string                       `json:"state"                enum:"открыта,править,принята,ложная"`
	Decided    *ExchangeFindingDecisionView `json:"decided,omitempty"    doc:"Ответ — только у отвеченной находки"`
	Closing    string                       `json:"closing"              doc:"Чем закрывается находка: answer — ответом человека, fix — правкой карты (ошибка проверки), act — действием (правило с признаком act)"                                                                                               enum:"answer,fix,act"`
}

func (v *ExchangeFindingsView) FromView(f *exchange.FindingsView) {
	*v = ExchangeFindingsView{
		Open: f.Open, Audits: make([]ExchangeFindingRunView, len(f.Audits)), Findings: make([]ExchangeMapFindingView, len(f.Findings)),
	}
	if f.Check != nil {
		v.Check = &ExchangeMapCheckView{CheckedAt: f.Check.CheckedAt, Revision: f.Check.Revision}
	}
	for i, r := range f.Audits {
		v.Audits[i] = ExchangeFindingRunView(r)
	}
	for i, it := range f.Findings {
		v.Findings[i].FromItem(it)
	}
}

func (v *ExchangeMapFindingView) FromItem(it exchange.FindingItem) {
	*v = ExchangeMapFindingView{
		Kind: it.Kind, Code: it.Code, Ref: it.Ref, Field: it.Field, Audit: it.Audit, Lens: it.Lens, Severity: it.Severity,
		Title: it.Title, Risk: it.Risk, Suggestion: it.Suggestion, Evidence: it.Evidence, At: it.At, State: it.State,
		Closing: it.Closing,
	}
	if it.Decided != nil {
		v.Decided = &ExchangeFindingDecisionView{By: it.Decided.By, At: it.Decided.At, Why: it.Decided.Why}
	}
}

type ExchangeSyncFindingsInput struct {
	ID    string `doc:"ID проекта"                                                                                      maxLength:"64"  path:"id"`
	Map   string `doc:"Папка карты в docs/xpm"                                                                          maxLength:"100" path:"map"   pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
	Audit string `doc:"Скилл смыслового аудита, который прошёл карту: xpm-audit"                                        maxLength:"64"  path:"audit"`
	Body  struct {
		Lenses   []string             `json:"lenses"         doc:"Лучи, которые прошли карту: ответившие и неприменимые; от 1 до 50, без check"`
		Refs     []string             `json:"refs,omitempty" doc:"Прогон шёл только по этим элементам; нет — по всей карте"`
		At       string               `json:"at"             doc:"Время прогона, RFC 3339 с поясом; одно на прогон"`
		SeenLoad *time.Time           `json:"seen_load"      doc:"Отметка загрузки, с которой агент открыл карту: folder.loaded.at из getMap, null — карту не загружали; сверяется до миллисекунды"`
		Findings []ExchangeRunFinding `json:"findings"       doc:"Находки прогона, до 500; ключ — code, ref и field — не повторяется"`
	}
}

type ExchangeRunFinding struct {
	Code       string `json:"code"            doc:"Правило аудита"`
	Ref        string `json:"ref"             doc:"Адрес элемента; карта целиком — xpm:map:<карта>"`
	Field      string `json:"field,omitempty" doc:"Поле элемента; находка об элементе целиком — поля нет"`
	Lens       string `json:"lens"            doc:"Луч находки — один из lenses прогона"`
	Severity   string `json:"severity"        doc:"Тяжесть словом: ошибка, предупреждение или подсказка"`
	Title      string `json:"title"`
	Risk       string `json:"risk"            doc:"Чем грозит"`
	Suggestion string `json:"suggestion"      doc:"Как исправить"`
	Evidence   string `json:"evidence"        doc:"На чём основана"`
}

type ExchangeSyncFindingsOutput struct {
	Body struct {
		Data ExchangeFindingsSyncView `json:"data"`
	}
}

type ExchangeFindingKeyView struct {
	Code  string `json:"code"`
	Ref   string `json:"ref"`
	Field string `json:"field,omitempty"`
}

type ExchangeFindingsSyncView struct {
	Added    []ExchangeFindingKeyView `json:"added"    doc:"Новые находки прогона, в конце файла, «открыта»"`
	Updated  []ExchangeFindingKeyView `json:"updated"  doc:"Находки, которые прогон дал снова: тексты, тяжесть и время — из прогона, состояние и ответ — прежние"`
	Removed  []ExchangeFindingKeyView `json:"removed"  doc:"Убранные: «открыта» и «править», которых прогон не дал, и решения из lost"`
	Kept     []ExchangeMapFindingView `json:"kept"     doc:"«Принята» и «ложная», которые прогон дал снова: их прогон не поднимает"`
	Lost     []ExchangeFindingKeyView `json:"lost"     doc:"Решения, убранные вместе с элементом"`
	Taken    []ExchangeFindingKeyView `json:"taken"    doc:"Ключ занят находкой другого аудита, луча вне прогона или решением по проверке карты: прогон её не пишет"`
	Neighbor []ExchangeFindingKeyView `json:"neighbor" doc:"У элемента соседней карты: в прогон той карты с refs"`
	Report   []ExchangeFindingKeyView `json:"report"   doc:"Элемента в карте нет: только в отчёт аудита"`
}

func (v *ExchangeFindingsSyncView) FromSync(s *exchange.FindingsSync) {
	*v = ExchangeFindingsSyncView{
		Added: keyViews(s.Added), Updated: keyViews(s.Updated), Removed: keyViews(s.Removed),
		Kept: make([]ExchangeMapFindingView, len(s.Kept)), Lost: keyViews(s.Lost), Taken: keyViews(s.Taken),
		Neighbor: keyViews(s.Neighbor), Report: keyViews(s.Report),
	}
	for i, it := range s.Kept {
		v.Kept[i].FromItem(it)
	}
}

func keyViews(keys []exchange.FindingKey) []ExchangeFindingKeyView {
	out := make([]ExchangeFindingKeyView, len(keys))
	for i, k := range keys {
		out[i] = ExchangeFindingKeyView(k)
	}
	return out
}

type ExchangeAnswerFindingInput struct {
	ID   string `doc:"ID проекта"                        maxLength:"64"  path:"id"`
	Map  string `doc:"Папка карты в docs/xpm"            maxLength:"100" path:"map" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
	Body struct {
		Code     string     `json:"code"            doc:"Правило находки"                                                                                                                                                                                                                                        maxLength:"2000"                                                 minLength:"1"`
		Ref      string     `json:"ref"             doc:"Адрес элемента находки"                                                                                                                                                                                                                                 maxLength:"2000"                                                 minLength:"1"`
		Field    *string    `json:"field,omitempty" doc:"Поле находки; null или нет — находка об элементе целиком"                                                                                                                                                                                               maxLength:"2000"                                                 nullable:"true"`
		Answer   string     `json:"answer"          doc:"Ответ: править — «Нужна правка», принята — «Так задумано», ложная — «Находка ложная», открыта — «Отменить»: находка снова ждёт ответа"                                                                                                                  enum:"открыта,править,принята,ложная"`
		Why      string     `json:"why,omitempty"   doc:"Причина ответа: у «принята» и «ложная» — обязательно"                                                                                                                                                                                                   maxLength:"2000"`
		SeenLoad *time.Time `json:"seen_load"       doc:"Отметка загрузки, с которой открыт вид: folder.loaded.at из getMap, null — карту не загружали; сверяется до миллисекунды"`
	}
}

type ExchangeAnswerFindingOutput struct {
	Body struct {
		Data ExchangeMapFindingView `json:"data"`
	}
}
