package changesfile

import (
	"bytes"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/platform/layeryaml"
)

// Append — файл правок карты mapRef с правками changes в конце. Список правок — последний ключ файла и пишется
// блоком: прежний текст остаётся байт в байт, новые правки дописываются в конец с отступом его пунктов. Иначе, и у
// нового файла (source nil), — весь файл в виде писателя файлов слоя.
func (c Codec) Append(source []byte, mapRef string, changes []journal.Change) ([]byte, error) {
	items := make([]*yaml.Node, 0, len(changes))
	for _, ch := range changes {
		n, err := changeNode(ch)
		if err != nil {
			return nil, fmt.Errorf("%w: change %d: %w", journal.ErrInvalidJournal, ch.N, err)
		}
		items = append(items, n)
	}
	if source == nil {
		return written(layeryaml.Marshal(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{mapping(
			"context", scalar("!!int", strconv.Itoa(journal.FormatVersion)), "map", scalar("!!str", mapRef),
			"changes", &yaml.Node{Kind: yaml.SequenceNode, Content: items},
		)}}, nil))
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(source, &doc); err != nil {
		return nil, fmt.Errorf("%w: %w", journal.ErrInvalidJournal, err)
	}
	old, err := c.Parse(source)
	if err != nil {
		return nil, err
	}
	if out, ok := c.appendTail(source, &doc, items, old.Changes); ok {
		return out, nil
	}
	layeryaml.Order(&doc, reflect.TypeFor[file]())
	root := doc.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "changes" {
			list := root.Content[i+1]
			list.Style &^= yaml.FlowStyle
			list.Content = append(list.Content, items...)
		}
	}
	return written(layeryaml.Marshal(&doc, source))
}

// written — текст писателя; файл, который писатель не пишет, — ErrInvalidJournal.
func written(out []byte, err error) ([]byte, error) {
	if err != nil {
		return nil, fmt.Errorf("%w: %w", journal.ErrInvalidJournal, err)
	}
	return out, nil
}

// appendTail — дозапись в конец: список правок — последний ключ, пишется блоком, его первый пункт начинается с «- »,
// а итог читается прежними правками old как были и всеми новыми: перевод строки, который дозапись ставит в конец
// файла, меняет значение блока «|» в конце.
func (c Codec) appendTail(source []byte, doc *yaml.Node, items []*yaml.Node, old []journal.Change) ([]byte, bool) {
	root := doc.Content[0]
	last := root.Content[len(root.Content)-1]
	if root.Content[len(root.Content)-2].Value != "changes" || last.Kind != yaml.SequenceNode ||
		last.Style&yaml.FlowStyle != 0 || len(last.Content) == 0 {
		return nil, false
	}
	line := string(bytes.Split(source, []byte("\n"))[last.Content[0].Line-1])
	text := strings.TrimLeft(line, " ")
	if !strings.HasPrefix(text, "- ") {
		return nil, false
	}
	tail, err := layeryaml.Items(items, len(line)-len(text))
	if err != nil {
		return nil, false
	}
	out := bytes.Clone(source)
	if !bytes.HasSuffix(out, []byte("\n")) {
		out = append(out, '\n')
	}
	out = append(out, tail...)
	d, err := c.Parse(out)
	if err != nil || len(d.Changes) != len(old)+len(items) || !reflect.DeepEqual(d.Changes[:len(old)], old) {
		return nil, false
	}
	return out, true
}

func changeNode(c journal.Change) (*yaml.Node, error) {
	items := &yaml.Node{Kind: yaml.SequenceNode}
	for _, it := range c.Items {
		n := mapping("ref", scalar("!!str", it.Ref))
		if it.Field != "" {
			n.Content = append(n.Content, scalar("!!str", "field"), scalar("!!str", it.Field))
		}
		n.Content = append(n.Content, scalar("!!str", "op"), scalar("!!str", it.Op))
		for _, v := range []struct {
			key  string
			data []byte
		}{{"before", it.Before}, {"after", it.After}} {
			if v.data == nil {
				continue
			}
			value, err := layeryaml.FromJSON(v.data)
			if err != nil {
				return nil, fmt.Errorf("item %s %s: %w", it.Ref, v.key, err)
			}
			n.Content = append(n.Content, scalar("!!str", v.key), value)
		}
		items.Content = append(items.Content, n)
	}
	n := mapping("n", scalar("!!int", strconv.Itoa(c.N)), "at", scalar("!!str", c.At), "by", scalar("!!str", c.By),
		"action", scalar("!!str", c.Action), "items", items)
	if c.State != "" {
		n.Content = append(n.Content, scalar("!!str", "state"), scalar("!!str", c.State))
	}
	if d := c.Decided; d != nil {
		n.Content = append(n.Content, scalar("!!str", "decided"), mapping("by", scalar("!!str", d.By),
			"at", scalar("!!str", d.At), "n", scalar("!!int", strconv.Itoa(d.N))))
	}
	return n, nil
}

// mapping — отображение из пар «ключ, узел» по порядку.
func mapping(pairs ...any) *yaml.Node {
	n := &yaml.Node{Kind: yaml.MappingNode}
	for i := 0; i+1 < len(pairs); i += 2 {
		n.Content = append(n.Content, scalar("!!str", pairs[i].(string)), pairs[i+1].(*yaml.Node))
	}
	return n
}

func scalar(tag, value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value}
}
