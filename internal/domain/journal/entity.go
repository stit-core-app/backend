package journal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Journal — журнал правок карты проекта: файл map.changes.yaml как есть (nil — файла нет) и его правки по номерам.
// Адрес карты — xpm:map:<slug>.
type Journal struct {
	ID        string
	ProjectID string
	Slug      string
	Source    []byte
	Changes   []Change
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Change — правка журнала: номер, время строкой как в файле, автор, действие, адреса её элементов по порядку, сами
// элементы и разбор.
type Change struct {
	N       int
	At      string
	By      string
	Action  string
	Refs    []string
	Items   []Item
	State   string
	Decided *Decision
}

// Item — элемент правки: адрес, поле первого уровня (пусто — элемент целиком), вид и значения до и после — JSON по
// схеме слоя, nil — значения нет.
type Item struct {
	Ref    string
	Field  string
	Op     string
	Before json.RawMessage
	After  json.RawMessage
}

// Decision — разбор правки: кто, когда и номер правки confirm или reject, которой её разобрали; From — какой правка
// была до разбора, допущением или столкновением, если файл правок это пишет (пусто — не пишет).
type Decision struct {
	N    int
	By   string
	At   string
	From string
}

// Head — журнал карты без правок: версия — номер последней правки, время последней правки строкой как в файле и её
// автор (правок нет — 0 и пустые строки) и число неразобранных правок.
type Head struct {
	Version int
	At      string
	By      string
	Pending int
}

// Document — файл правок карты по схеме общего контекста: адрес карты и правки по порядку файла.
type Document struct {
	MapRef  string
	Changes []Change
}

// NewJournal — журнал карты slug проекта из разобранного файла правок: адрес этой карты, номера по порядку с 1,
// значения по образцам схемы, разбор — только у разобранной правки и правкой confirm или reject после неё. Файл
// хранится своей копией.
func NewJournal(projectID, slug string, doc Document, source []byte) (*Journal, error) {
	j := &Journal{ProjectID: projectID, Slug: slug, Source: slices.Clone(source), Changes: append([]Change{}, doc.Changes...)}
	if len(slug) > maxSlugLen || !slugPattern.MatchString(slug) || doc.MapRef != j.Ref() {
		return nil, fmt.Errorf("%w: changes of map %q in the folder %q", ErrInvalidJournal, doc.MapRef, slug)
	}
	for i, c := range doc.Changes {
		if bad := invalid(c, i+1, doc.Changes); bad != "" {
			return nil, fmt.Errorf("%w: change %d: %s", ErrInvalidJournal, i+1, bad)
		}
	}
	return j, nil
}

// invalid — чем правка n журнала changes нарушает схему; пусто — ничем.
func invalid(c Change, n int, changes []Change) string {
	switch {
	case c.N != n:
		return fmt.Sprintf("number %d out of order", c.N)
	case !validAt(c.At) || strings.TrimSpace(c.By) == "" || !actionPattern.MatchString(c.Action):
		return "at, by or action not by the schema"
	case len(c.Refs) == 0 || slices.ContainsFunc(c.Refs, func(r string) bool { return !refPattern.MatchString(r) }):
		return "no items or an item address not by the schema"
	case strings.ContainsRune(c.By, 0) || slices.ContainsFunc(c.Refs, func(r string) bool { return strings.ContainsRune(r, 0) }):
		return "the author or an item address with the NUL character"
	case slices.ContainsFunc(c.Items, func(it Item) bool { return withNUL(it.Before) || withNUL(it.After) }):
		return "a value with the NUL character"
	case !slices.Contains([]string{"", StateAssumed, StateCollision, StateConfirmed, StateRejected}, c.State):
		return fmt.Sprintf("unknown state %q", c.State)
	case (c.Decided != nil) != (c.State == StateConfirmed || c.State == StateRejected):
		return "decided goes with the state of a decided change only"
	case c.Decided != nil && !decidedBy(*c.Decided, n, changes):
		return "decided is not a later confirm or reject of this journal"
	}
	return ""
}

// withNUL — есть ли в значении JSON символ NUL: его не держат ни JSONB, ни строки базы.
func withNUL(v json.RawMessage) bool {
	dec := json.NewDecoder(bytes.NewReader(v))
	for {
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		if s, ok := tok.(string); ok && strings.ContainsRune(s, 0) {
			return true
		}
	}
}

func decidedBy(d Decision, n int, changes []Change) bool {
	return d.N > n && d.N <= len(changes) && slices.Contains([]string{ActionConfirm, ActionReject}, changes[d.N-1].Action) &&
		validAt(d.At) && strings.TrimSpace(d.By) != "" && !strings.ContainsRune(d.By, 0)
}

func validAt(at string) bool {
	_, err := time.Parse(time.RFC3339Nano, at)
	return atPattern.MatchString(at) && err == nil
}

// Ref — адрес карты журнала.
func (j *Journal) Ref() string { return "xpm:map:" + j.Slug }

// Version — номер последней правки, версия карты; правок нет — 0.
func (j *Journal) Version() int {
	if len(j.Changes) == 0 {
		return 0
	}
	return j.Changes[len(j.Changes)-1].N
}

// Pending — неразобранные правки: допущение агента и столкновение, по порядку журнала.
func (j *Journal) Pending() []Change {
	out := []Change{}
	for _, c := range j.Changes {
		if c.State == StateAssumed || c.State == StateCollision {
			out = append(out, c)
		}
	}
	return out
}

// Locked — адреса элементов неразобранных правок без повторов, по порядку журнала: их меняет только разбор.
func (j *Journal) Locked() []string {
	out, seen := []string{}, map[string]bool{}
	for _, c := range j.Pending() {
		for _, r := range c.Refs {
			if !seen[r] {
				seen[r] = true
				out = append(out, r)
			}
		}
	}
	return out
}
