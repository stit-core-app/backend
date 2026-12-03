// Package mapfile — файл карты слоя КПО map.yaml: строгий разбор по схеме map.schema.json — лишний ключ на любой
// глубине и чужой тип не проходят. Значения закрытых списков и образцы полей вне адресов проверяет утилита слоя.
package mapfile

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"

	"go.yaml.in/yaml/v3"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
)

type Codec struct{}

func New() xpm.MapCodec { return Codec{} }

func (Codec) Parse(data []byte) (xpm.MapDocument, error) {
	var f file
	if err := strict(data, &f); err != nil {
		return xpm.MapDocument{}, fmt.Errorf("%w: %w", xpm.ErrInvalidMap, err)
	}
	switch {
	case f.XPM == nil || f.Map == nil:
		return xpm.MapDocument{}, fmt.Errorf("%w: no xpm or map", xpm.ErrInvalidMap)
	case *f.XPM != xpm.FormatVersion:
		return xpm.MapDocument{}, fmt.Errorf("%w: xpm %d in the file, the application knows %d", xpm.ErrFormatVersionMismatch,
			*f.XPM, xpm.FormatVersion)
	}
	if misplaced := f.misplaced(); len(misplaced) > 0 {
		return xpm.MapDocument{}, fmt.Errorf("%w: %v", xpm.ErrInvalidMap, misplaced)
	}
	return f.document(), nil
}

// Passport — модальность и цель из паспорта файла; разбор без проверок схемы: файл в базе прошёл строгий разбор, отказ
// здесь — сбой.
func (Codec) Passport(data []byte) (xpm.Passport, error) {
	var f struct {
		Map struct {
			Modality string `yaml:"modality"`
			Purpose  string `yaml:"purpose"`
		} `yaml:"map"`
	}
	if err := yaml.Unmarshal(data, &f); err != nil {
		return xpm.Passport{}, fmt.Errorf("map passport: %w", err)
	}
	return xpm.Passport{Modality: f.Map.Modality, Purpose: f.Map.Purpose}, nil
}

// Tree — файл деревом для JSON: псевдонимы и слияние «<<» раскрыты, значения — по типам YAML, а то, чего в JSON нет, —
// текстом файла: дата и время, бесконечность и NaN, ключ объекта. Файл в базе прошёл строгий разбор: отказ здесь — сбой.
func (Codec) Tree(data []byte) (map[string]any, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("map tree: %w", err)
	}
	asText(&doc)
	var tree map[string]any
	if err := doc.Decode(&tree); err != nil {
		return nil, fmt.Errorf("map tree: decode: %w", err)
	}
	return tree, nil
}

// notFinite — бесконечность и NaN в YAML: в JSON таких чисел нет.
var notFinite = regexp.MustCompile(`^[-+]?\.(?:inf|Inf|INF|nan|NaN|NAN)$`)

// asText — тег строки значению, которого нет в JSON, и ключу объекта; псевдоним в ключе — копией строки, а не тегом
// узла, на который он ссылается: тот может быть и значением.
func asText(n *yaml.Node) {
	switch {
	case n.Kind == yaml.ScalarNode && (n.ShortTag() == "!!timestamp" || n.ShortTag() == "!!float" && notFinite.MatchString(n.Value)):
		n.Tag = "!!str"
	case n.Kind == yaml.MappingNode:
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			if key.Kind == yaml.AliasNode && key.Alias.Kind == yaml.ScalarNode {
				*key = yaml.Node{Kind: yaml.ScalarNode, Value: key.Alias.Value}
			}
			if key.Kind == yaml.ScalarNode && key.ShortTag() != "!!merge" {
				key.Tag = "!!str"
			}
		}
	}
	for _, c := range n.Content {
		asText(c)
	}
}

// maxKeys — предел ключей объекта карты: повторы ключей декодер ищет попарно, и время растёт квадратом их числа, а
// разделы узла (sections) схема слоя не ограничивает. У объектов схемы ключей меньше.
const maxKeys = 256

// strict — один документ YAML в v без лишних ключей на любой глубине. Объект шире maxKeys не доходит до декодера.
func strict(data []byte, v any) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return err
	}
	if n := wide(&doc); n != nil {
		return fmt.Errorf("line %d: more than %d keys in an object", n.Line, maxKeys)
	}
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

// wide — первый объект шире maxKeys ключей. Псевдоним — лист обхода: узел, на который он ссылается, обойдён на своём
// месте.
func wide(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.MappingNode && len(n.Content) > 2*maxKeys {
		return n
	}
	for _, child := range n.Content {
		if w := wide(child); w != nil {
			return w
		}
	}
	return nil
}

// textOr — поле схемы «строка или объект» (oneOf). Узел разбирает декодер файла: объект строг к лишним ключам, якорь
// вне объекта и слияние «<<» находятся, а псевдоним на объект идёт в счёт предела раздувания декодера и не копирует
// строк.
type textOr[T any] struct {
	Text   string
	Object *T
}

// UnmarshalYAML — форма с функцией разбора: только она отдаёт узел декодеру файла, Decode узла завёл бы новый.
func (t *textOr[T]) UnmarshalYAML(unmarshal func(any) error) error {
	var typeErr *yaml.TypeError
	if err := unmarshal(&t.Text); !errors.As(err, &typeErr) {
		return err
	}
	t.Object = new(T)
	return unmarshal(t.Object)
}

type file struct {
	XPM       *int       `yaml:"xpm"`
	Map       *passport  `yaml:"map"`
	Lanes     []lane     `yaml:"lanes"`
	Stages    []stage    `yaml:"stages"`
	Channels  []channel  `yaml:"channels"`
	Nodes     []node     `yaml:"nodes"`
	Links     []link     `yaml:"links"`
	Zones     []zone     `yaml:"zones"`
	Corridors []corridor `yaml:"corridors"`
	Legend    []sign     `yaml:"legend"`
}

type passport struct {
	Name        string    `yaml:"name"`
	System      string    `yaml:"system"`
	Purpose     string    `yaml:"purpose"`
	Position    string    `yaml:"position"`
	Modality    string    `yaml:"modality"`
	Pair        string    `yaml:"pair"`
	Perspective string    `yaml:"perspective"`
	Boundary    *boundary `yaml:"boundary"`
	Status      string    `yaml:"status"`
	Authors     []string  `yaml:"authors"`
	Context     string    `yaml:"context"`
	Refs        []ref     `yaml:"refs"`
}

type boundary struct {
	Start string `yaml:"start"`
	End   string `yaml:"end"`
}

type ref struct {
	Ref   string `yaml:"ref"`
	Rel   string `yaml:"rel"`
	Why   string `yaml:"why"`
	Claim *claim `yaml:"claim"`
}

type claim struct {
	State  string `yaml:"state"`
	By     string `yaml:"by"`
	At     string `yaml:"at"`
	Origin string `yaml:"origin"`
}

type lane struct {
	ID       string `yaml:"id"`
	Name     string `yaml:"name"`
	Kind     string `yaml:"kind"`
	Form     string `yaml:"form"`
	External *bool  `yaml:"external"`
	Refs     []ref  `yaml:"refs"`
	Note     string `yaml:"note"`
	Rows     []row  `yaml:"rows"`
}

type row struct {
	ID      string `yaml:"id"`
	Name    string `yaml:"name"`
	Channel string `yaml:"channel"`
}

type stage struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
	From string `yaml:"from"`
}

type channel struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
	Refs []ref  `yaml:"refs"`
	Note string `yaml:"note"`
}

type item = textOr[itemObject]

type itemObject struct {
	Text    string `yaml:"text"`
	Nature  string `yaml:"nature"`
	Channel string `yaml:"channel"`
}

type means struct {
	Text    string `yaml:"text"`
	Status  string `yaml:"status"`
	Channel string `yaml:"channel"`
}

type remedy = textOr[remedyObject]

type remedyObject struct {
	Text   string `yaml:"text"`
	Status string `yaml:"status"`
}

type barrier struct {
	Text     string   `yaml:"text"`
	Remedies []remedy `yaml:"remedies"`
	Basis    string   `yaml:"basis"`
}

type participant = textOr[participantObject]

type participantObject struct {
	Name string `yaml:"name"`
	Form string `yaml:"form"`
	Refs []ref  `yaml:"refs"`
}

type node struct {
	ID            string              `yaml:"id"`
	Type          string              `yaml:"type"`
	Lane          string              `yaml:"lane"`
	Row           string              `yaml:"row"`
	Name          string              `yaml:"name"`
	Note          string              `yaml:"note"`
	At            *int                `yaml:"at"`
	Edge          string              `yaml:"edge"`
	Control       *string             `yaml:"control"`
	ControlReason string              `yaml:"control_reason"`
	Optional      *bool               `yaml:"optional"`
	Condition     *string             `yaml:"condition"`
	Joint         []participant       `yaml:"joint"`
	WIP           *bool               `yaml:"wip"`
	Basis         string              `yaml:"basis"`
	Channels      []string            `yaml:"channels"`
	In            []item              `yaml:"in"`
	Out           []item              `yaml:"out"`
	Actions       []string            `yaml:"actions"`
	Barriers      []barrier           `yaml:"barriers"`
	Means         []means             `yaml:"means"`
	Ideas         []string            `yaml:"ideas"`
	Insights      []string            `yaml:"insights"`
	Thoughts      []string            `yaml:"thoughts"`
	Feelings      []string            `yaml:"feelings"`
	Sections      map[string][]string `yaml:"sections"`
	Map           string              `yaml:"map"`
	Refs          []ref               `yaml:"refs"`
	Table         *table              `yaml:"table"`
	Role          *string             `yaml:"role"`
	Source        *string             `yaml:"source"`
	Code          *string             `yaml:"code"`
	Attach        *string             `yaml:"attach"`
}

type table struct {
	Columns []string   `yaml:"columns"`
	Rows    []tableRow `yaml:"rows"`
}

type tableRow struct {
	Cells   []string `yaml:"cells"`
	To      *string  `yaml:"to"`
	Label   *string  `yaml:"label"`
	Verdict *string  `yaml:"verdict"`
}

type link struct {
	From      string `yaml:"from"`
	To        string `yaml:"to"`
	Type      string `yaml:"type"`
	Style     string `yaml:"style"`
	Back      *bool  `yaml:"back"`
	Direction string `yaml:"direction"`
	Label     string `yaml:"label"`
	Channel   string `yaml:"channel"`
	Delay     *delay `yaml:"delay"`
}

type delay struct {
	Time   string `yaml:"time"`
	Reason string `yaml:"reason"`
}

type zone struct {
	ID    string   `yaml:"id"`
	Kind  string   `yaml:"kind"`
	From  string   `yaml:"from"`
	To    string   `yaml:"to"`
	Lanes []string `yaml:"lanes"`
	Note  string   `yaml:"note"`
}

type corridor struct {
	ID    string `yaml:"id"`
	From  string `yaml:"from"`
	To    string `yaml:"to"`
	Event string `yaml:"event"`
	Note  string `yaml:"note"`
}

type sign struct {
	Sign    string `yaml:"sign"`
	Meaning string `yaml:"meaning"`
}
