package layeryaml

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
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
		case escaped(r):
			fmt.Fprintf(b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return nil
}

// FromJSON — узел значения из JSON: ключи в порядке текста и без повторов, {…} и […] — пока помещаются в строку, у
// узлов нет строк исходника. Разбор — encoding/json, а не YAML: строку JSON YAML читал бы по своим правилам — NEL,
// LS и PS сворачивал бы, DEL и C1 не пускал, пару суррогатов в \u не собирал.
func FromJSON(data []byte) (*yaml.Node, error) {
	if !utf8.Valid(data) || !json.Valid(data) {
		return nil, ErrUnsupported
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	n, err := jsonNode(dec)
	if err != nil {
		return nil, ErrUnsupported
	}
	return n, nil
}

// jsonNode — значение JSON с текущего места разбора; вложение ограничивает encoding/json, предел писателя
// проверяют JSON и Marshal. Сбой разбора — ошибкой при узле null: знака у сбоя нет.
func jsonNode(dec *json.Decoder) (*yaml.Node, error) {
	tok, err := dec.Token()
	switch v := tok.(type) {
	case json.Delim:
		return jsonCollection(dec, v)
	case string:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}, nil
	case json.Number:
		tag := "!!int"
		if strings.ContainsAny(v.String(), ".eE") {
			tag = "!!float"
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: v.String()}, nil
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(v)}, nil
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}, err
}

// jsonCollection — {…} или […] после открывающей скобки: ключ, который уже был, — ErrUnsupported, как у YAML.
func jsonCollection(dec *json.Decoder, open json.Delim) (*yaml.Node, error) {
	n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
	keys := map[string]bool{}
	if open == '{' {
		n.Kind, n.Tag = yaml.MappingNode, "!!map"
	}
	for dec.More() {
		if n.Kind == yaml.MappingNode {
			tok, err := dec.Token()
			key, ok := tok.(string)
			if err != nil || !ok || keys[key] {
				return nil, errors.Join(err, ErrUnsupported)
			}
			keys[key] = true
			n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key})
		}
		c, err := jsonNode(dec)
		if err != nil {
			return nil, err
		}
		n.Content = append(n.Content, c)
	}
	_, err := dec.Token()
	return n, err
}
