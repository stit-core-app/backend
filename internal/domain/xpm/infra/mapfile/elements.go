package mapfile

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/platform/layeryaml"
)

// lists — списки корня файла с элементами по адресу и вид их элементов; вид узла — его type.
var lists = []struct{ key, kind string }{
	{"lanes", "lane"},
	{"stages", "stage"},
	{"channels", "channel"},
	{"nodes", ""},
	{"zones", "zone"},
	{"corridors", "corridor"},
}

// kinds — список корня файла по виду элемента: у точки, триггера и события список общий.
var kinds = map[string]string{
	"lane": "lanes", "stage": "stages", "channel": "channels", "point": "nodes", "trigger": "nodes", "event": "nodes",
	"zone": "zones", "corridor": "corridors",
}

// mapFields — поля элемента «карта» в корне файла, а не в паспорте: у линий и легенды своих адресов нет.
var mapFields = []string{"links", "legend"}

// kindTypes — тип элемента вида в файле: поля первого уровня — его ключи; у точки, триггера и события тип общий, у
// карты — паспорт.
var kindTypes = map[string]reflect.Type{
	"lane": reflect.TypeFor[lane](), "stage": reflect.TypeFor[stage](), "channel": reflect.TypeFor[channel](),
	"point": reflect.TypeFor[node](), "trigger": reflect.TypeFor[node](), "event": reflect.TypeFor[node](),
	"zone": reflect.TypeFor[zone](), "corridor": reflect.TypeFor[corridor](), "map": reflect.TypeFor[passport](),
}

// Fields — ключи типа элемента вида kind в файле, у карты — ещё линии и легенда; вида нет — nil.
func (Codec) Fields(kind string) []string {
	t, ok := kindTypes[kind]
	if !ok {
		return nil
	}
	out := make([]string, 0, t.NumField()+len(mapFields))
	for i := range t.NumField() {
		out = append(out, strings.Split(t.Field(i).Tag.Get("yaml"), ",")[0])
	}
	if kind == "map" {
		out = append(out, mapFields...)
	}
	return out
}

// Elements — элементы карты по адресу: значения — JSON по схеме слоя, элемент «карта» — паспорт с линиями и легендой.
// Файл читается деревом YAML без проверок схемы: так читают и карту, собранную из журнала. Адрес, который повторяется, —
// ErrInvalidMap: такой элемент не узнать.
func (Codec) Elements(data []byte, slug string) (xpm.Elements, error) {
	root, err := tree(data)
	if err != nil {
		return xpm.Elements{}, err
	}
	layeryaml.Order(root, reflect.TypeFor[file]())
	return elements(root, slug)
}

// Rebuild — карта из элементов правок журнала по порядку, начиная с пустой; элементы подготовки карты — не её файла.
// Элемент правки, который не встаёт (адрес не этой карты, элемента нет или он уже есть), пропускается и считается:
// такую карту журнал не объясняет, её доводит перенос.
func (Codec) Rebuild(slug string, items []xpm.Item) (xpm.Rebuilt, error) {
	root := &yaml.Node{Kind: yaml.MappingNode}
	skipped := 0
	for _, it := range items {
		if it.Ref != "xpm:prep:"+slug && apply(root, slug, it) != nil {
			skipped++
		}
	}
	layeryaml.Order(root, reflect.TypeFor[file]())
	els, err := elements(root, slug)
	if err != nil {
		return xpm.Rebuilt{}, err
	}
	return xpm.Rebuilt{Elements: els, Skipped: skipped}, nil
}

// Apply — map.yaml после элементов правки по порядку: ключи — по схеме, комментарии и пустые строки файла — на месте,
// неизменённые значения — в своём виде. Элемент, который не встаёт, и значение правки не того типа, что в схеме (число
// в поле-строке, строка «yes» в логическом поле), — ErrInvalidMap: значение файла порядок схемы приводит к её типу, а
// значение правки — нет, иначе в карте и в журнале оно разошлось бы. Остальное схемой не проверяется: его проверяет
// разбор.
func (Codec) Apply(data []byte, slug string, items []xpm.Item) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%w: not a mapping", xpm.ErrInvalidMap)
	}
	for _, it := range items {
		if err := apply(doc.Content[0], slug, it); err != nil {
			return nil, fmt.Errorf("%w: %s %s %s: %w", xpm.ErrInvalidMap, it.Op, it.Ref, it.Field, err)
		}
	}
	values := map[*yaml.Node]string{}
	editValues(&doc, values)
	layeryaml.Order(&doc, reflect.TypeFor[file]())
	for n, tag := range values {
		if n.Tag != tag {
			return nil, fmt.Errorf("%w: an edit value is not of the schema type", xpm.ErrInvalidMap)
		}
	}
	out, err := layeryaml.Marshal(&doc, data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", xpm.ErrInvalidMap, err)
	}
	return out, nil
}

// editValues — скаляры правки с их тегами: у узлов из JSON правки нет строки исходника, у узлов файла она есть.
func editValues(n *yaml.Node, out map[*yaml.Node]string) {
	if n.Kind == yaml.ScalarNode && n.Line == 0 {
		out[n] = n.Tag
	}
	for _, c := range n.Content {
		editValues(c, out)
	}
}

func tree(data []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%w: not a mapping", xpm.ErrInvalidMap)
	}
	return doc.Content[0], nil
}

func elements(root *yaml.Node, slug string) (xpm.Elements, error) {
	out := xpm.Elements{Values: map[string]json.RawMessage{}, Refs: []string{}, Lanes: []string{}}
	add := func(ref string, n *yaml.Node) error {
		if _, ok := out.Values[ref]; ok {
			return fmt.Errorf("%w: %s repeats", xpm.ErrInvalidMap, ref)
		}
		v, err := layeryaml.JSON(n)
		if err != nil {
			return fmt.Errorf("%w: %s: %w", xpm.ErrInvalidMap, ref, err)
		}
		out.Values[ref], out.Refs = v, append(out.Refs, ref)
		return nil
	}
	if passport := valueOf(root, "map"); passport != nil {
		whole := &yaml.Node{Kind: yaml.MappingNode, Content: slices.Clone(passport.Content)}
		for _, k := range mapFields {
			if v := valueOf(root, k); v != nil {
				whole.Content = append(whole.Content, keyNode(k), v)
			}
		}
		if err := add("xpm:map:"+slug, whole); err != nil {
			return xpm.Elements{}, err
		}
	}
	for _, l := range lists {
		for _, el := range entries(root, l.key) {
			kind := l.kind
			if kind == "" {
				kind = textOf(el, "type")
			}
			if err := add("xpm:"+kind+":"+slug+"/"+textOf(el, "id"), el); err != nil {
				return xpm.Elements{}, err
			}
			if l.key == "lanes" {
				out.Lanes = append(out.Lanes, textOf(el, "id"))
			}
		}
	}
	return out, nil
}

func apply(root *yaml.Node, slug string, it xpm.Item) error {
	kind, id, ok := splitRef(it.Ref, slug)
	switch {
	case !ok:
		return refused("address not of this map")
	case kind == "map":
		return applyMap(root, it)
	case kinds[kind] == "":
		return refused("no list for the kind")
	}
	key := kinds[kind]
	list := valueOf(root, key)
	i := -1
	if list != nil && list.Kind == yaml.SequenceNode {
		i = slices.IndexFunc(list.Content, func(n *yaml.Node) bool {
			n = resolve(n)
			return textOf(n, "id") == id && (key != "nodes" || textOf(n, "type") == kind)
		})
	}
	switch {
	case it.Field == "id" || key == "nodes" && it.Field == "type":
		return refused("the field of the address")
	case it.Field != "":
		if i < 0 {
			return refused("no element")
		}
		return setField(resolve(list.Content[i]), it)
	case it.Op == xpm.OpAdd:
		if i >= 0 {
			return refused("the element is there")
		}
		v, err := element(it.After, key, kind, id)
		if err != nil {
			return err
		}
		list = ensureList(root, key)
		list.Content = append(list.Content, v)
		return nil
	case i < 0:
		return refused("no element")
	case it.Op == xpm.OpChange:
		v, err := element(it.After, key, kind, id)
		if err != nil {
			return err
		}
		list.Content[i] = keep(resolve(list.Content[i]), v)
	case it.Op == xpm.OpRemove:
		list.Content = slices.Delete(list.Content, i, i+1)
	case it.Op == xpm.OpMove:
		return move(list, i, it.After)
	default:
		return refused("unknown op")
	}
	return nil
}

// element — новое значение элемента списка key: отображение с id адреса, у узла — и с type вида; блоком, поля — по
// shapeField.
func element(data json.RawMessage, key, kind, id string) (*yaml.Node, error) {
	v, err := fromJSON(data)
	if err != nil {
		return nil, err
	}
	if v.Kind != yaml.MappingNode || textOf(v, "id") != id || key == "nodes" && textOf(v, "type") != kind {
		return nil, refused("value not of the address")
	}
	v.Style &^= yaml.FlowStyle
	for i := 1; i < len(v.Content); i += 2 {
		shapeField(v.Content[i])
	}
	return v, nil
}

func applyMap(root *yaml.Node, it xpm.Item) error {
	if it.Field != "" {
		target := valueOf(root, "map")
		if slices.Contains(mapFields, it.Field) {
			target = root
		}
		if target == nil || target.Kind != yaml.MappingNode {
			return refused("no passport")
		}
		return setField(target, it)
	}
	switch it.Op {
	case xpm.OpAdd, xpm.OpChange:
		v, err := fromJSON(it.After)
		if err != nil {
			return err
		}
		if v.Kind != yaml.MappingNode {
			return refused("map value not an object")
		}
		passport := &yaml.Node{Kind: yaml.MappingNode}
		for _, k := range mapFields {
			drop(root, k)
		}
		for i := 0; i+1 < len(v.Content); i += 2 {
			if slices.Contains(mapFields, v.Content[i].Value) {
				put(root, v.Content[i].Value, shapeField(v.Content[i+1]))
				continue
			}
			passport.Content = append(passport.Content, v.Content[i], shapeField(v.Content[i+1]))
		}
		put(root, "map", passport)
	case xpm.OpRemove:
		for _, k := range append([]string{"map"}, mapFields...) {
			drop(root, k)
		}
	default:
		return refused("unknown op for the map")
	}
	return nil
}

// setField — поле первого уровня элемента: добавление и изменение ставят значение, удаление убирает ключ.
func setField(m *yaml.Node, it xpm.Item) error {
	switch it.Op {
	case xpm.OpAdd, xpm.OpChange:
		v, err := fromJSON(it.After)
		if err != nil {
			return err
		}
		put(m, it.Field, shapeField(v))
	case xpm.OpRemove:
		if !drop(m, it.Field) {
			return refused("no field")
		}
	default:
		return refused("unknown op for a field")
	}
	return nil
}

// move ставит элемент i списка сразу за соседом из after, null — первым; соседа нет — элемент остаётся на месте.
func move(list *yaml.Node, i int, after json.RawMessage) error {
	var neighbour *string
	if err := json.Unmarshal(after, &neighbour); err != nil {
		return refused("neighbour not an id")
	}
	rest := slices.Delete(slices.Clone(list.Content), i, i+1)
	at := 0
	if neighbour != nil {
		j := slices.IndexFunc(rest, func(n *yaml.Node) bool { return textOf(resolve(n), "id") == *neighbour })
		if j < 0 {
			return nil
		}
		at = j + 1
	}
	list.Content = slices.Insert(rest, at, list.Content[i])
	return nil
}

// keep — новый узел на месте старого: комментарии старого остаются, равные по данным поля и элементы списка — старыми
// узлами в своём виде, с переносами текста и комментариями.
func keep(old, n *yaml.Node) *yaml.Node {
	if sameData(old, n) {
		return old
	}
	n.HeadComment, n.LineComment, n.FootComment = old.HeadComment, old.LineComment, old.FootComment
	switch {
	case old.Kind == yaml.MappingNode && n.Kind == yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			if j := keyAt(old, n.Content[i].Value); j >= 0 {
				n.Content[i] = old.Content[j]
				n.Content[i+1] = keep(resolve(old.Content[j+1]), n.Content[i+1])
			}
		}
	case old.Kind == yaml.SequenceNode && n.Kind == yaml.SequenceNode:
		used := make([]bool, len(old.Content))
		for i, c := range n.Content {
			for j, o := range old.Content {
				if !used[j] && sameData(o, c) {
					used[j], n.Content[i] = true, o
					break
				}
			}
		}
	}
	return n
}

func sameData(a, b *yaml.Node) bool {
	ja, errA := layeryaml.JSON(a)
	jb, errB := layeryaml.JSON(b)
	var va, vb any
	return errA == nil && errB == nil && json.Unmarshal(ja, &va) == nil && json.Unmarshal(jb, &vb) == nil &&
		reflect.DeepEqual(va, vb)
}

// shapeField — вид нового значения поля: отображение и список с объектами — блоком, их объекты и списки строк — {…} и
// […], пока помещаются в строку.
func shapeField(n *yaml.Node) *yaml.Node {
	switch n.Kind {
	case yaml.MappingNode:
		n.Style &^= yaml.FlowStyle
		for i := 1; i < len(n.Content); i += 2 {
			if c := n.Content[i]; c.Kind == yaml.SequenceNode && slices.ContainsFunc(c.Content, collection) {
				c.Style &^= yaml.FlowStyle
			}
		}
	case yaml.SequenceNode:
		if slices.ContainsFunc(n.Content, collection) {
			n.Style &^= yaml.FlowStyle
		}
	}
	return n
}

func collection(n *yaml.Node) bool { return n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode }

// splitRef — вид и id элемента по адресу этой карты; у карты целиком id нет.
func splitRef(ref, slug string) (string, string, bool) {
	rest, ok := strings.CutPrefix(ref, "xpm:")
	if !ok {
		return "", "", false
	}
	kind, path, ok := strings.Cut(rest, ":")
	if kind == "map" {
		return kind, "", ok && path == slug
	}
	id, inMap := strings.CutPrefix(path, slug+"/")
	return kind, id, ok && inMap && id != ""
}

func ensureList(root *yaml.Node, key string) *yaml.Node {
	if l := valueOf(root, key); l != nil && l.Kind == yaml.SequenceNode {
		l.Style &^= yaml.FlowStyle
		return l
	}
	l := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	put(root, key, l)
	return l
}

func entries(root *yaml.Node, key string) []*yaml.Node {
	l := valueOf(root, key)
	if l == nil || l.Kind != yaml.SequenceNode {
		return nil
	}
	out := make([]*yaml.Node, 0, len(l.Content))
	for _, n := range l.Content {
		out = append(out, resolve(n))
	}
	return out
}

func keyAt(m *yaml.Node, k string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if resolve(m.Content[i]).Value == k {
			return i
		}
	}
	return -1
}

func valueOf(m *yaml.Node, k string) *yaml.Node {
	if i := keyAt(m, k); i >= 0 {
		return resolve(m.Content[i+1])
	}
	return nil
}

func textOf(m *yaml.Node, k string) string {
	if v := valueOf(m, k); v != nil && v.Kind == yaml.ScalarNode {
		return v.Value
	}
	return ""
}

func put(m *yaml.Node, k string, v *yaml.Node) {
	if i := keyAt(m, k); i >= 0 {
		m.Content[i+1] = keep(resolve(m.Content[i+1]), v)
		return
	}
	m.Content = append(m.Content, keyNode(k), v)
}

func drop(m *yaml.Node, k string) bool {
	i := keyAt(m, k)
	if i >= 0 {
		m.Content = slices.Delete(m.Content, i, i+2)
	}
	return i >= 0
}

func keyNode(k string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k} }

func fromJSON(data json.RawMessage) (*yaml.Node, error) {
	n, err := layeryaml.FromJSON(data)
	if err != nil {
		return nil, refused("value not JSON")
	}
	return n, nil
}

func resolve(n *yaml.Node) *yaml.Node {
	for n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}

func refused(why string) error { return fmt.Errorf("%w: %s", xpm.ErrInvalidMap, why) }
