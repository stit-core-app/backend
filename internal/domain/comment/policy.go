package comment

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// FormatVersion — номер формата файлов общего контекста (context в map.comments.yaml), который знает приложение.
const FormatVersion = 1

// Состояния ветки: решённую можно открыть снова.
const (
	StateOpen     = "открыт"
	StateResolved = "решён"
)

// Шаблоны схемы общего контекста: адрес элемента, поле первого уровня и время RFC 3339 с поясом.
var (
	refPattern   = regexp.MustCompile(`^[a-z]+:[a-z][a-z0-9-]*(:\S+)?$`)
	fieldPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	atPattern    = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])-(0[1-9]|[12][0-9]|3[01])T([01][0-9]|2[0-3]):[0-5][0-9]:[0-5][0-9](\.[0-9]+)?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)
)

// invalid — чем ветка файла нарушает схему общего контекста; пусто — ничем.
func invalid(r Record) string {
	switch {
	case r.N < 1:
		return "number below 1"
	case !refPattern.MatchString(r.Ref) || r.Field != "" && !fieldPattern.MatchString(r.Field):
		return "ref or field not by the schema"
	case r.State != StateOpen && r.State != StateResolved:
		return fmt.Sprintf("unknown state %q", r.State)
	case (r.State == StateResolved) != (r.Resolved != nil):
		return "resolved stamp does not match the state"
	case r.Resolved != nil && (!text(r.Resolved.By) || moment(r.Resolved.At).IsZero()):
		return "resolved stamp not by the schema"
	case len(r.Posts) == 0:
		return "no posts"
	}
	var last time.Time
	for i, p := range r.Posts {
		at := moment(p.At)
		switch {
		case !text(p.By) || !text(p.Text) || at.IsZero():
			return fmt.Sprintf("post %d not by the schema", i+1)
		case at.Before(last):
			return fmt.Sprintf("post %d is earlier than the one before it", i+1)
		}
		last = at
	}
	return ""
}

// text — подпись или текст по схеме: есть не пробел, без NUL.
func text(s string) bool {
	return strings.TrimSpace(s) != "" && !strings.ContainsRune(s, 0)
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
