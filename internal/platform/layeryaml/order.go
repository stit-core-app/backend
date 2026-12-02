package layeryaml

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Format — текст файла data в виде писателя: дерево в порядке схемы t и Marshal.
func Format(data []byte, t reflect.Type) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnsupported, err)
	}
	Order(&doc, t)
	return Marshal(&doc, data)
}

// OneOf — тип схемы «строка или объект»: объект пишется в порядке полей типа, который называет метод.
type OneOf interface {
	ObjectType() reflect.Type
}

var oneOfType = reflect.TypeFor[OneOf]()

// bool11 — логические YAML 1.1, которых нет в YAML 1.2, и их значение.
var bool11 = map[string]string{
	"yes": "true", "Yes": "true", "YES": "true", "on": "true", "On": "true", "ON": "true",
	"no": "false", "No": "false", "NO": "false", "off": "false", "Off": "false", "OFF": "false",
}

// Order ставит дерево n в порядок схемы: слияния «<<» раскрыты, ключи отображений — по порядку полей типа t с тегом
// yaml (чужие — следом, в порядке файла), ключи отображения-map — в порядке файла; скаляр в поле-строке и ключ
// отображения-map со строковым ключом становятся строкой (id: 5 → id: "5"), логическое YAML 1.1 без кавычек в
// логическом поле — логическим YAML 1.2 (external: yes → external: true): yaml.v3 читает его строкой, а утилита слоя
// (PyYAML) — логическим, и строкой в кавычках карта стала бы не по схеме.
func Order(n *yaml.Node, t reflect.Type) {
	expand(n, 0)
	order(n, t)
}

func order(n *yaml.Node, t reflect.Type) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Implements(oneOfType) {
		if n.Kind == yaml.MappingNode {
			order(n, reflect.Zero(t).Interface().(OneOf).ObjectType())
			return
		}
		t = reflect.TypeFor[string]()
	}
	switch {
	case n.Kind == yaml.DocumentNode:
		for _, c := range n.Content {
			order(c, t)
		}
	case n.Kind == yaml.ScalarNode && t.Kind() == reflect.String && n.ShortTag() != "!!str" && n.ShortTag() != "!!null":
		n.Tag = "!!str"
	case n.Kind == yaml.ScalarNode && t.Kind() == reflect.Bool && n.ShortTag() == "!!str" && n.Style == 0 && bool11[n.Value] != "":
		n.Tag, n.Value = "!!bool", bool11[n.Value]
	case n.Kind == yaml.SequenceNode && t.Kind() == reflect.Slice:
		for _, c := range n.Content {
			order(c, t.Elem())
		}
	case n.Kind == yaml.MappingNode && t.Kind() == reflect.Map:
		for i := 0; i+1 < len(n.Content); i += 2 {
			order(n.Content[i], t.Key())
			order(n.Content[i+1], t.Elem())
		}
	case n.Kind == yaml.MappingNode && t.Kind() == reflect.Struct:
		orderFields(n, t)
	}
}

func orderFields(n *yaml.Node, t reflect.Type) {
	fields := map[string]reflect.StructField{}
	rank := map[string]int{}
	for i := range t.NumField() {
		f := t.Field(i)
		if name, _, _ := strings.Cut(f.Tag.Get("yaml"), ","); name != "" {
			fields[name], rank[name] = f, i
		}
	}
	pairs := make([][2]*yaml.Node, 0, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		pairs = append(pairs, [2]*yaml.Node{n.Content[i], n.Content[i+1]})
	}
	at := func(p [2]*yaml.Node) int {
		if r, ok := rank[p[0].Value]; ok {
			return r
		}
		return t.NumField()
	}
	slices.SortStableFunc(pairs, func(a, b [2]*yaml.Node) int { return at(a) - at(b) })
	n.Content = n.Content[:0]
	for _, p := range pairs {
		n.Content = append(n.Content, p[0], p[1])
		if f, ok := fields[p[0].Value]; ok {
			order(p[1], f.Type)
		}
	}
}

// expand раскрывает слияния «<<» во всех отображениях дерева: свои ключи главнее, из нескольких источников — первый.
// Псевдонимы не обходятся: узел якоря раскрывается на своём месте.
func expand(n *yaml.Node, depth int) {
	if depth > maxDepth {
		return
	}
	if n.Kind == yaml.MappingNode {
		merge(n, depth)
	}
	for _, c := range n.Content {
		expand(c, depth+1)
	}
}

func merge(m *yaml.Node, depth int) {
	own, sources := []*yaml.Node{}, []*yaml.Node{}
	have := map[string]bool{}
	for i := 0; i+1 < len(m.Content); i += 2 {
		k, v := deref(m.Content[i]), m.Content[i+1]
		if k.Kind == yaml.ScalarNode && k.ShortTag() == "!!merge" {
			sources = append(sources, v)
			continue
		}
		own = append(own, m.Content[i], v)
		have[k.Value] = true
	}
	for _, src := range sources {
		src = deref(src)
		maps := []*yaml.Node{src}
		if src.Kind == yaml.SequenceNode {
			maps = src.Content
		}
		for _, mp := range maps {
			mp = deref(mp)
			if mp.Kind != yaml.MappingNode || depth > maxDepth {
				continue
			}
			merge(mp, depth+1)
			for i := 0; i+1 < len(mp.Content); i += 2 {
				if k := deref(mp.Content[i]); !have[k.Value] {
					own = append(own, clone(mp.Content[i]), clone(mp.Content[i+1]))
					have[k.Value] = true
				}
			}
		}
	}
	m.Content = own
}

// clone — копия узла слияния: порядок и строки схемы на новом месте не меняют источник. Псевдонимы остаются
// псевдонимами.
func clone(n *yaml.Node) *yaml.Node {
	c := *n
	c.Content = make([]*yaml.Node, 0, len(n.Content))
	for _, ch := range n.Content {
		c.Content = append(c.Content, clone(ch))
	}
	return &c
}

func deref(n *yaml.Node) *yaml.Node {
	for n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}
