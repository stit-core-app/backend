// Package changesfile — файл правок карты map.changes.yaml: строгий разбор по схеме общего контекста
// context.schema.json — лишний ключ на любой глубине, чужой тип и не тот вид файла не проходят. Значения полей
// проверяет журнал, календарь и словари — утилита слоя.
package changesfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"

	"go.yaml.in/yaml/v3"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/platform/layeryaml"
)

// fieldPattern — поле первого уровня элемента, когда правка касается одного поля.
var fieldPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

type Codec struct{}

func New() journal.JournalCodec { return Codec{} }

func (Codec) Parse(data []byte) (journal.Document, error) {
	var f file
	if err := strict(data, &f); err != nil {
		return journal.Document{}, fmt.Errorf("%w: %w", journal.ErrInvalidJournal, err)
	}
	switch {
	case f.Context == nil || f.Map == nil || f.Changes == nil:
		return journal.Document{}, fmt.Errorf("%w: no context, map or changes", journal.ErrInvalidJournal)
	case *f.Context != journal.FormatVersion:
		return journal.Document{}, fmt.Errorf("%w: context %d in the file, the application knows %d",
			journal.ErrFormatVersionMismatch, *f.Context, journal.FormatVersion)
	}
	doc := journal.Document{MapRef: *f.Map, Changes: []journal.Change{}}
	for _, c := range *f.Changes {
		refs, items := []string{}, []journal.Item{}
		for _, it := range c.Items {
			if bad := it.invalid(); bad != "" {
				return journal.Document{}, fmt.Errorf("%w: change %d: item %s: %s", journal.ErrInvalidJournal, c.N, it.Ref, bad)
			}
			ji, err := it.item()
			if err != nil {
				return journal.Document{}, fmt.Errorf("%w: change %d: item %s: %w", journal.ErrInvalidJournal, c.N, it.Ref, err)
			}
			refs, items = append(refs, it.Ref), append(items, ji)
		}
		ch := journal.Change{N: c.N, At: c.At, By: c.By, Action: c.Action, Refs: refs, Items: items, State: c.State}
		if c.Decided != nil {
			ch.Decided = &journal.Decision{N: c.Decided.N, By: c.Decided.By, At: c.Decided.At, From: c.Decided.From}
		}
		doc.Changes = append(doc.Changes, ch)
	}
	return doc, nil
}

// strict — один документ YAML в v без лишних ключей на любой глубине.
func strict(data []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		return err
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return errors.New("more than one YAML document")
	}
	return nil
}

// file — файл правок: из списков общего контекста у него только changes.
type file struct {
	Context *int      `yaml:"context"`
	Map     *string   `yaml:"map"`
	Changes *[]change `yaml:"changes"`
}

type change struct {
	N       int       `yaml:"n"`
	At      string    `yaml:"at"`
	By      string    `yaml:"by"`
	Action  string    `yaml:"action"`
	Items   []item    `yaml:"items"`
	State   string    `yaml:"state"`
	Decided *decision `yaml:"decided"`
}

type decision struct {
	By   string `yaml:"by"`
	At   string `yaml:"at"`
	N    int    `yaml:"n"`
	From string `yaml:"from"`
}

// item — элемент правки: before и after — любое значение схемы слоя, узел нужен, чтобы отличить null от отсутствия.
type item struct {
	Ref    string    `yaml:"ref"`
	Field  string    `yaml:"field"`
	Op     string    `yaml:"op"`
	Before yaml.Node `yaml:"before"`
	After  yaml.Node `yaml:"after"`
}

// invalid — чем элемент нарушает схему (allOf по виду правки); пусто — ничем.
func (it item) invalid() string {
	before, after := it.Before.Kind != 0, it.After.Kind != 0
	switch {
	case it.Ref == "" || it.Field != "" && !fieldPattern.MatchString(it.Field):
		return "no ref or a field not by the schema"
	case !slices.Contains([]string{"добавление", "изменение", "удаление", "перестановка"}, it.Op):
		return fmt.Sprintf("unknown op %q", it.Op)
	case it.Op == "добавление" && (before || !after), it.Op == "удаление" && (!before || after),
		(it.Op == "изменение" || it.Op == "перестановка") && (!before || !after):
		return "before and after do not match the op"
	case it.Op == "перестановка" && (!neighbour(it.Before) || !neighbour(it.After)):
		return "a move takes the id of the left neighbour or null"
	}
	return ""
}

// item — элемент журнала: значения до и после — JSON с ключами в порядке файла.
func (it item) item() (journal.Item, error) {
	out := journal.Item{Ref: it.Ref, Field: it.Field, Op: it.Op}
	for _, v := range []struct {
		node *yaml.Node
		to   *json.RawMessage
	}{{&it.Before, &out.Before}, {&it.After, &out.After}} {
		if v.node.Kind == 0 {
			continue
		}
		data, err := layeryaml.JSON(v.node)
		if err != nil {
			return journal.Item{}, err
		}
		*v.to = data
	}
	return out, nil
}

// neighbour — сосед слева у перестановки: id строкой или null — первое место. У псевдонима — значение якоря, а не его
// имя.
func neighbour(n yaml.Node) bool {
	for n.Kind == yaml.AliasNode {
		n = *n.Alias
	}
	return n.ShortTag() == "!!null" || n.ShortTag() == "!!str" && n.Value != ""
}
