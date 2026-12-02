package xpm

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// Edit — действие над картой: адрес элемента, поле первого уровня и значение по схеме слоя. Новому элементу — адрес
// вида без id или с id; значение — элемент без id: его ставит адрес.
type Edit struct {
	Action string
	Ref    string
	Field  string
	Value  json.RawMessage
}

// Plan — элементы правки действия e над картой slug: значения до — из карты cur, новому узлу — следующий номер его вида,
// какого не было ни в карте, ни в журнале (taken). Карта устойчивая — ErrMapStable; элемента или поля нет —
// ErrElementNotFound; id занят — ErrIDTaken; значение то же — ErrNothingChanged; действие не по виду — ErrInvalidEdit.
// Ссылки внутри карты после правки проверяет её разбор.
func Plan(slug string, cur Elements, taken []string, e Edit) ([]Item, error) {
	kind, id, ok := splitAddress(e.Ref, slug)
	switch {
	case stable(cur, slug):
		return nil, ErrMapStable
	case !ok || len(e.Value) > 0 && !json.Valid(e.Value):
		return nil, ErrInvalidEdit
	case e.Action == ActionAdd:
		return planAdd(slug, cur, slices.Concat(cur.Refs, taken), kind, id, e)
	case e.Action == ActionEdit:
		return planEdit(cur, kind, e)
	case e.Action == ActionRemove:
		return planRemove(slug, cur, kind, id, e)
	}
	return nil, ErrInvalidEdit
}

// planAdd — новый элемент в конце своего списка: id из адреса или, у узла без id, следующий номер.
func planAdd(slug string, cur Elements, used []string, kind, id string, e Edit) ([]Item, error) {
	node := slices.Contains(nodeTypes, kind)
	switch {
	case kind == "map" || e.Field != "" || id == "" && !node:
		return nil, ErrInvalidEdit
	case id == "":
		id = nextNumber(slug, kind, used)
	case !idPattern.MatchString(id):
		return nil, ErrInvalidEdit
	}
	if slices.ContainsFunc(used, sameID(slug, kind, id)) {
		return nil, ErrIDTaken
	}
	after, ok := withID(e.Value, kind, id)
	if !ok {
		return nil, ErrInvalidEdit
	}
	return []Item{{Ref: "xpm:" + kind + ":" + slug + "/" + id, Op: OpAdd, After: after}}, nil
}

// planEdit — поле первого уровня элемента: поля не было — добавление, пустое значение — удаление поля, иначе —
// изменение. Id, вид узла и статус карты правкой поля не меняют: от них зависят адрес и правила карты.
func planEdit(cur Elements, kind string, e Edit) ([]Item, error) {
	switch {
	case e.Field == "" || e.Field == "id":
		return nil, ErrInvalidEdit
	case e.Field == "type" && slices.Contains(nodeTypes, kind), e.Field == "status" && kind == "map":
		return nil, ErrInvalidEdit
	}
	value, ok := cur.Values[e.Ref]
	if !ok {
		return nil, ErrElementNotFound
	}
	obj, _ := fields(value)
	before, had := obj.values[e.Field]
	empty := isEmpty(e.Value)
	switch {
	case empty && !had:
		return nil, ErrNothingChanged
	case empty:
		return []Item{{Ref: e.Ref, Field: e.Field, Op: OpRemove, Before: before}}, nil
	case !had:
		return []Item{{Ref: e.Ref, Field: e.Field, Op: OpAdd, After: e.Value}}, nil
	case sameJSON(before, e.Value):
		return nil, ErrNothingChanged
	}
	return []Item{{Ref: e.Ref, Field: e.Field, Op: OpChange, Before: before, After: e.Value}}, nil
}

// planRemove — элемент уходит с карты, узел — вместе со своими линиями; удаление поля — правка поля пустым значением.
func planRemove(slug string, cur Elements, kind, id string, e Edit) ([]Item, error) {
	switch {
	case !isEmpty(e.Value):
		return nil, ErrInvalidEdit
	case e.Field != "":
		return planEdit(cur, kind, Edit{Ref: e.Ref, Field: e.Field})
	case kind == "map":
		return nil, ErrInvalidEdit
	}
	value, ok := cur.Values[e.Ref]
	if !ok {
		return nil, ErrElementNotFound
	}
	items := []Item{}
	if slices.Contains(nodeTypes, kind) {
		items = append(items, linksWithout(cur, slug, id)...)
	}
	return append(items, Item{Ref: e.Ref, Op: OpRemove, Before: value}), nil
}

// linksWithout — изменение поля links карты: список без линий узла id; линий у узла нет — ничего.
func linksWithout(cur Elements, slug, id string) []Item {
	ref := "xpm:map:" + slug
	whole, _ := fields(cur.Values[ref])
	var links []json.RawMessage
	if json.Unmarshal(whole.values["links"], &links) != nil {
		return nil
	}
	kept := slices.DeleteFunc(slices.Clone(links), func(l json.RawMessage) bool {
		var ends struct{ From, To string }
		return json.Unmarshal(l, &ends) == nil && (ends.From == id || ends.To == id)
	})
	if len(kept) == len(links) {
		return nil
	}
	parts := make([][]byte, len(kept))
	for i, l := range kept {
		parts[i] = l
	}
	after := slices.Concat([]byte("["), bytes.Join(parts, []byte(",")), []byte("]"))
	return []Item{{Ref: ref, Field: "links", Op: OpChange, Before: whole.values["links"], After: after}}
}

// nextNumber — номер нового узла вида kind: на единицу больше любого номера с его буквой у узлов в адресах used карты
// slug. Точка — «N» (у «7.1» номер 7), триггер — «ТN», событие — «СN»; id узлов у всех видов общий.
func nextNumber(slug, kind string, used []string) string {
	letter, top := nodeLetters[kind], 0
	for _, ref := range used {
		k, id, ok := splitAddress(ref, slug)
		if !ok || !slices.Contains(nodeTypes, k) {
			continue
		}
		digits, ok := strings.CutPrefix(id, letter)
		head, _, _ := strings.Cut(digits, ".")
		if n, err := strconv.Atoi(head); ok && err == nil && n > top {
			top = n
		}
	}
	return letter + strconv.Itoa(top+1)
}

// sameID — адрес с id нового элемента: того же вида, а у узла — любого вида узла: id узлов в карте общий.
func sameID(slug, kind, id string) func(string) bool {
	node := slices.Contains(nodeTypes, kind)
	return func(ref string) bool {
		k, i, ok := splitAddress(ref, slug)
		return ok && i == id && (k == kind || node && slices.Contains(nodeTypes, k))
	}
}

// withID — значение нового элемента с id адреса первым полем, у узла за ним — type вида: id — по образцу схемы, в
// кавычках Go он тот же, что в JSON. Значение не объект, с id или с type другого вида — false.
func withID(value json.RawMessage, kind, id string) (json.RawMessage, bool) {
	obj, ok := fields(value)
	if !ok || slices.Contains(obj.keys, "id") {
		return nil, false
	}
	node := slices.Contains(nodeTypes, kind)
	t, typed := obj.values["type"]
	if typed && (!node || !sameJSON(t, json.RawMessage(strconv.Quote(kind)))) {
		return nil, false
	}
	head := `{"id":` + strconv.Quote(id)
	if node && !typed {
		head += `,"type":` + strconv.Quote(kind)
	}
	if len(obj.keys) > 0 {
		head += ","
	}
	return json.RawMessage(head + string(bytes.TrimSpace(value)[1:])), true
}

// isEmpty — значения нет: пусто или null.
func isEmpty(v json.RawMessage) bool {
	return len(bytes.TrimSpace(v)) == 0 || bytes.Equal(bytes.TrimSpace(v), []byte("null"))
}

// stable — карта устойчивая по статусу паспорта.
func stable(cur Elements, slug string) bool {
	whole, _ := fields(cur.Values["xpm:map:"+slug])
	return sameJSON(whole.values["status"], json.RawMessage(`"stable"`))
}

// splitAddress — вид и id элемента по адресу карты slug: у карты целиком id нет, адрес вида без id — новый элемент.
func splitAddress(ref, slug string) (string, string, bool) {
	rest, ok := strings.CutPrefix(ref, "xpm:")
	kind, path, found := strings.Cut(rest, ":")
	switch {
	case !ok || !found:
		return "", "", false
	case kind == "map":
		return kind, "", path == slug
	case path == slug:
		return kind, "", slices.Contains(listKinds, kind)
	}
	id, inMap := strings.CutPrefix(path, slug+"/")
	return kind, id, inMap && slices.Contains(listKinds, kind)
}
