package changesfile

import (
	"fmt"
	"reflect"
	"strconv"

	"go.yaml.in/yaml/v3"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/platform/layeryaml"
)

// Decide — файл правок карты mapRef после разбора или его отмены: у правки decided — статус и разбор (нет разбора — нет
// и ключа), правки changes — в конце. Правка в середине списка меняется, поэтому файл переписывается в виде писателя
// файлов слоя.
func (c Codec) Decide(source []byte, mapRef string, decided journal.Change, changes []journal.Change) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(source, &doc); err != nil {
		return nil, fmt.Errorf("%w: %w", journal.ErrInvalidJournal, err)
	}
	old, err := c.Parse(source)
	if err != nil {
		return nil, err
	}
	if old.MapRef != mapRef || decided.N < 1 || decided.N > len(old.Changes) {
		return nil, fmt.Errorf("%w: change %d of %s is not in the file", journal.ErrInvalidJournal, decided.N, mapRef)
	}
	// Список или правка псевдонимом: правка на месте поменяла бы и узел якоря.
	list := value(doc.Content[0], "changes")
	if list == nil || list.Kind != yaml.SequenceNode || list.Content[decided.N-1].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%w: changes are not a list of changes", journal.ErrInvalidJournal)
	}
	node := list.Content[decided.N-1]
	set(node, "state", scalar("!!str", decided.State))
	if decided.Decided == nil {
		unset(node, "decided")
	} else {
		set(node, "decided", mapping("by", scalar("!!str", decided.Decided.By), "at", scalar("!!str", decided.Decided.At),
			"n", scalar("!!int", strconv.Itoa(decided.Decided.N))))
	}
	for _, ch := range changes {
		n, err := changeNode(ch)
		if err != nil {
			return nil, fmt.Errorf("%w: change %d: %w", journal.ErrInvalidJournal, ch.N, err)
		}
		list.Content = append(list.Content, n)
	}
	layeryaml.Order(&doc, reflect.TypeFor[file]())
	return written(layeryaml.Marshal(&doc, source))
}

// value — значение ключа key отображения m; nil — ключа нет.
func value(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// set — значение v ключа key отображения m: прежнее заменяется, новый ключ ложится в конец.
func set(m *yaml.Node, key string, v *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content[i+1] = v
			return
		}
	}
	m.Content = append(m.Content, scalar("!!str", key), v)
}

// unset — ключ key отображения m убран вместе со значением; нет ключа — m та же.
func unset(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return
		}
	}
}
