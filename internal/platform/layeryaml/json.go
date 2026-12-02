package layeryaml

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// JSON — значение узла в JSON с ключами в порядке дерева, слияния «<<» раскрыты: так значения правок журнала ходят
// вне YAML. Дата без кавычек — строкой, как в файле.
func JSON(n *yaml.Node) ([]byte, error) {
	var b bytes.Buffer
	expand(n, 0)
	if err := writeJSON(&b, n, 0); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func writeJSON(b *bytes.Buffer, n *yaml.Node, depth int) error {
	for n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	if depth > maxDepth || b.Len() > maxSize {
		return ErrUnsupported
	}
	switch n.Kind {
	case yaml.MappingNode:
		b.WriteByte('{')
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i]
			for k.Kind == yaml.AliasNode {
				k = k.Alias
			}
			if k.Kind != yaml.ScalarNode || k.ShortTag() == "!!merge" {
				return ErrUnsupported
			}
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeString(b, k.Value); err != nil {
				return err
			}
			b.WriteByte(':')
			if err := writeJSON(b, n.Content[i+1], depth+1); err != nil {
				return err
			}
		}
		b.WriteByte('}')
		return nil
	case yaml.SequenceNode:
		b.WriteByte('[')
		for i, c := range n.Content {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeJSON(b, c, depth+1); err != nil {
				return err
			}
		}
		b.WriteByte(']')
		return nil
	case yaml.ScalarNode:
		return scalarJSON(b, n)
	}
	return ErrUnsupported
}

func scalarJSON(b *bytes.Buffer, n *yaml.Node) error {
	switch n.ShortTag() {
	case "!!str", "!!timestamp":
		return writeString(b, n.Value)
	case "!!null":
		b.WriteString("null")
	case "!!bool":
		var v bool
		if n.Decode(&v) != nil {
			return ErrUnsupported
		}
		b.WriteString(strconv.FormatBool(v))
	case "!!int":
		var v int64
		if n.Decode(&v) != nil {
			return ErrUnsupported
		}
		b.WriteString(strconv.FormatInt(v, 10))
	case "!!float":
		var v float64
		if n.Decode(&v) != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return ErrUnsupported
		}
		b.WriteString(strconv.FormatFloat(v, 'g', -1, 64))
	default:
		return ErrUnsupported
	}
	return nil
}

func writeString(b *bytes.Buffer, s string) error {
	if !utf8.ValidString(s) {
		return ErrUnsupported
	}
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20:
			fmt.Fprintf(b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return nil
}

// FromJSON — узел значения из JSON: ключи в порядке текста и без повторов, {…} и […] — пока помещаются в строку, у
// узлов нет строк исходника.
func FromJSON(data []byte) (*yaml.Node, error) {
	var doc yaml.Node
	var unique any
	if !json.Valid(data) || yaml.Unmarshal(data, &unique) != nil || yaml.Unmarshal(data, &doc) != nil {
		return nil, ErrUnsupported
	}
	n := doc.Content[0]
	detach(n)
	return n, nil
}

func detach(n *yaml.Node) {
	n.Line, n.Column = 0, 0
	if n.Kind == yaml.ScalarNode {
		n.Style = 0
	}
	for _, c := range n.Content {
		detach(c)
	}
}
