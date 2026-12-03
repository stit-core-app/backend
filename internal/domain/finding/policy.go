package finding

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Пределы прогона аудита: находок и лучей в прогоне, знаков в тексте.
const (
	maxRunFindings = 500
	maxRunLenses   = 50
	maxText        = 2000
)

// audits — скиллы смыслового аудита методов: только они шлют прогоны.
var audits = []string{"xpm-audit", "hypothesis-map-audit", "swot-audit", "interface-audit", "cross-audit"}

// states — состояния находки по схеме общего контекста.
var states = []string{StateOpen, StateFix, StateAccepted, StateFalse}

// severities — тяжесть словом канона по убыванию.
var severities = []string{SeverityError, SeverityWarning, SeverityHint}

// atPattern — время записи по профилю схемы общего контекста: RFC 3339 с поясом.
var atPattern = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])-(0[1-9]|[12][0-9]|3[01])T([01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9](\.[0-9]+)?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

// invalidRun — чем прогон in не по форме; пусто — по форме. Схему записи проверяет помощник слияния, здесь — пределы и
// то, без чего слияние тронуло бы чужое.
func invalidRun(in RunInput) string {
	switch {
	case !slices.Contains(audits, in.Audit):
		return fmt.Sprintf("audit %q is not an audit skill", in.Audit)
	case len(in.Lenses) == 0 || len(in.Lenses) > maxRunLenses:
		return "lenses: from 1 to 50"
	case slices.Contains(in.Lenses, CheckLens):
		return "the check lens is the layer utility's"
	case slices.ContainsFunc(in.Lenses, func(l string) bool { return !text(l) }):
		return "a lens is empty, over 2000 characters or with NUL"
	case len(in.Refs) > maxRunFindings || slices.ContainsFunc(in.Refs, func(r string) bool { return !text(r) }):
		return "refs: up to 500, not empty, without NUL"
	case moment(in.At).IsZero():
		return "at is not RFC 3339 with a zone"
	case len(in.Findings) > maxRunFindings:
		return "over 500 findings"
	}
	seen := map[Key]bool{}
	for i, f := range in.Findings {
		switch {
		case !slices.Contains(in.Lenses, f.Lens):
			return fmt.Sprintf("finding %d: lens %q is not among the lenses of the run", i+1, f.Lens)
		case !slices.Contains(severities, f.Severity):
			return fmt.Sprintf("finding %d: unknown severity %q", i+1, f.Severity)
		case !text(f.Code) || !text(f.Ref) || f.Field != "" && !text(f.Field):
			return fmt.Sprintf("finding %d: code, ref or field empty, over 2000 characters or with NUL", i+1)
		case !text(f.Title) || !text(f.Risk) || !text(f.Suggestion) || !text(f.Evidence):
			return fmt.Sprintf("finding %d: a text is empty, over 2000 characters or with NUL", i+1)
		case seen[f.Key]:
			return fmt.Sprintf("finding %d: the key code, ref, field repeats", i+1)
		}
		seen[f.Key] = true
	}
	return ""
}

// invalidRecord — чем запись файла находок нарушает схему общего контекста; пусто — ничем.
func invalidRecord(f Finding) string {
	switch {
	case !text(f.Code) || !text(f.Ref) || f.Field != "" && !text(f.Field) || !text(f.Audit) || !text(f.Lens):
		return "code, ref, field, audit or lens not by the schema"
	case !slices.Contains(severities, f.Severity):
		return fmt.Sprintf("unknown severity %q", f.Severity)
	case !text(f.Title) || !text(f.Risk) || !text(f.Suggestion) || !text(f.Evidence) || moment(f.At).IsZero():
		return "a text or at not by the schema"
	case !slices.Contains(states, f.State):
		return fmt.Sprintf("unknown state %q", f.State)
	case (f.State == StateOpen) != (f.Decided == nil):
		return "decided does not match the state"
	case f.Decided != nil && (!text(f.Decided.By) || moment(f.Decided.At).IsZero() || f.Decided.Why != "" && !text(f.Decided.Why)):
		return "decided not by the schema"
	case f.Settled() && f.Decided.Why == "":
		return "an accepted or false finding without a reason"
	}
	return ""
}

// answered — находка f после ответа in: «открыта» снимает ответ, другие ставят его с подписью, временем и причиной;
// «принята» и «ложная» — только с причиной. Тот же ответ с той же причиной — без изменений (false).
func answered(f Finding, in AnswerInput) (Finding, bool, error) {
	switch {
	case !slices.Contains(states, in.State):
		return f, false, fmt.Errorf("%w: unknown answer %q", ErrInvalid, in.State)
	case in.Why != "" && !text(in.Why):
		return f, false, fmt.Errorf("%w: the reason is empty, over 2000 characters or with NUL", ErrInvalid)
	case (in.State == StateAccepted || in.State == StateFalse) && in.Why == "":
		return f, false, ErrWhyRequired
	case f.State == in.State && (f.Decided == nil || f.Decided.Why == in.Why):
		return f, false, nil
	}
	f.State, f.Decided = in.State, nil
	if in.State != StateOpen {
		f.Decided = &Decision{By: in.By, At: in.At, Why: in.Why}
	}
	return f, true, nil
}

// closedByAnswer — можно ли ответом in закрыть находку f: ошибку проверки карты исправляют, находку правила с признаком
// act закрывает действие — им отвечать нельзя, только «Отменить» снимает прежний ответ.
func closedByAnswer(f Finding, in AnswerInput) error {
	switch {
	case !f.Machine() || in.State == StateOpen:
		return nil
	case f.Severity == SeverityError:
		return fmt.Errorf("%w: an error of the map check is fixed in the map", ErrAnswerNotAllowed)
	case slices.Contains(in.Acts, f.Code):
		return fmt.Errorf("%w: rule %s is closed by an action", ErrAnswerNotAllowed, f.Code)
	}
	return nil
}

// machine — решение по находке проверки item, сделанной в момент at, по канону: аудит — утилита, луч check, строка
// утилиты, «—» вместо «чем грозит» и «как исправить», основание — код правила; пока без ответа.
func machine(item CheckItem, at time.Time) Finding {
	return Finding{
		Key: item.Key, Audit: UtilityAudit, Lens: CheckLens, Severity: item.Severity, Title: item.Title, Risk: "—",
		Suggestion: "—", Evidence: "xpm.py check: " + item.Code, At: at.Format(time.RFC3339), State: StateOpen,
	}
}

// invalidCheck — чем итог проверки c не по форме; пусто — по форме: у находки — правило, адрес, тяжесть словом канона
// и строка утилиты, ключ не повторяется.
func invalidCheck(c Check) string {
	if c.Revision < 0 || c.CheckedAt.IsZero() {
		return "no revision or time"
	}
	seen := map[Key]bool{}
	for _, it := range c.Items {
		if !text(it.Code) || !text(it.Ref) || !slices.Contains(severities, it.Severity) || !text(it.Title) || seen[it.Key] {
			return fmt.Sprintf("finding %s of %s: no code, ref or line, unknown severity or a repeated key", it.Code, it.Ref)
		}
		seen[it.Key] = true
	}
	return ""
}

// text — значение по схеме: есть не пробел, не длиннее maxText знаков, без NUL.
func text(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= maxText && !strings.ContainsRune(s, 0)
}

// moment — время записи по профилю схемы; не по нему или такой даты нет — нулевое время.
func moment(at string) time.Time {
	if !atPattern.MatchString(at) {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return time.Time{}
	}
	return t
}
