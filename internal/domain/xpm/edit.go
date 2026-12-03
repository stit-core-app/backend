package xpm

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// Edit — действие над картой: адрес элемента, поле первого уровня и значение по схеме слоя. Новому элементу — адрес
// вида без id или с id; значение — элемент без id: его ставит адрес. У отмены — элементы отменяемой правки, у отмены
// разбора — элементы действующих правок без него (Restore), у подтверждения столкновения — его элементы: их значения
// после встают на место.
type Edit struct {
	Action   string
	Ref      string
	Field    string
	Value    json.RawMessage
	Undo     []Item
	Incoming []Item
	Restore  []Item
}

// Plan — элементы правки действия e над картой slug: значения до — из карты cur, новому элементу — id, какого не было
// ни в карте, ни в журнале (taken). Соединение и отмена — действия над картой целиком: адрес — xpm:map:<slug>. Карта
// устойчивая — ErrMapStable; элемента или поля нет — ErrElementNotFound; id занят — ErrIDTaken; линия между узлами уже
// есть — ErrLinkExists; отменяемое изменили после — ErrElementChanged; значение то же — ErrNothingChanged; действие не
// по виду — ErrInvalidEdit. Ссылки внутри карты после правки проверяет её разбор.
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
	case e.Action == ActionMove:
		return planMove(slug, cur, kind, id, e)
	case kind != "map":
		return nil, ErrInvalidEdit
	case e.Action == ActionConnect && (e.Field == "" || e.Field == "links"):
		return planConnect(slug, cur, e.Value)
	case e.Action == ActionUndo && e.Field == "":
		return planUndo(slug, cur, e.Undo)
	case e.Action == ActionConfirm && e.Field == "":
		return planConfirm(slug, cur, e.Incoming)
	}
	return nil, ErrInvalidEdit
}

// planAdd — новый элемент в конце своего списка: id из адреса, а без него — у узла следующий номер, у зоны и коридора
// — следующий номер с буквой, у дорожки, этапа и канала — латиницей из имени, как у утилиты слоя.
func planAdd(slug string, cur Elements, used []string, kind, id string, e Edit) ([]Item, error) {
	switch {
	case kind == "map" || e.Field != "":
		return nil, ErrInvalidEdit
	case id == "" && slices.Contains(nodeTypes, kind):
		id = nextNumber(slug, kind, used)
	case id == "":
		id = nextName(slug, kind, e.Value, used)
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
// изменение. Id, вид узла и статус карты правкой поля не меняют: от них зависят адрес и правила карты. Таблица
// решений без подписей веток берёт их с карты (keepLabels).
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
	if e.Field == "table" {
		e.Value = keepLabels(before, e.Value)
	}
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

// planConnect — линия между двумя разными узлами в конце поля links карты. Между парой узлов линия одна, как в правиле
// XPM-S03 утилиты слоя: две линии тока в разные стороны — возврат, остальное на той же паре — повтор. Узлы, вид и канал
// линии проверяет разбор карты после правки.
func planConnect(slug string, cur Elements, value json.RawMessage) ([]Item, error) {
	var link struct{ From, To, Type string }
	if _, ok := fields(value); !ok || json.Unmarshal(value, &link) != nil || link.From == "" || link.To == "" || link.From == link.To {
		return nil, ErrInvalidEdit
	}
	ref := "xpm:map:" + slug
	whole, _ := fields(cur.Values[ref])
	before, had := whole.values["links"]
	var links []json.RawMessage
	if had && json.Unmarshal(before, &links) != nil {
		return nil, ErrInvalidEdit
	}
	for _, l := range links {
		var ends struct{ From, To, Type string }
		if json.Unmarshal(l, &ends) != nil {
			continue
		}
		same := ends.From == link.From && ends.To == link.To
		back := ends.From == link.To && ends.To == link.From
		if same || back && (ends.Type != linkFlow || link.Type != linkFlow) {
			return nil, ErrLinkExists
		}
	}
	after := list(append(links, value))
	if !had {
		return []Item{{Ref: ref, Field: "links", Op: OpAdd, After: after}}, nil
	}
	return []Item{{Ref: ref, Field: "links", Op: OpChange, Before: before, After: after}}, nil
}

// planMove — перенос: дорожка встаёт за соседа слева по файлу, на карте — под него (значение — его id, null — первой),
// узел — на место {lane, row, at}.
func planMove(slug string, cur Elements, kind, id string, e Edit) ([]Item, error) {
	value, ok := cur.Values[e.Ref]
	switch {
	case e.Field != "" || kind != "lane" && !slices.Contains(nodeTypes, kind):
		return nil, ErrInvalidEdit
	case !ok:
		return nil, ErrElementNotFound
	case kind == "lane":
		return moveLane(cur, id, e)
	}
	return moveNode(value, e)
}

// moveLane — перестановка дорожки, как у переноса из файлов: до и после — соседи слева.
func moveLane(cur Elements, id string, e Edit) ([]Item, error) {
	var after *string
	if json.Unmarshal(e.Value, &after) != nil || after != nil && (*after == id || !slices.Contains(cur.Lanes, *after)) {
		return nil, ErrInvalidEdit
	}
	before, target := neighbour(cur.Lanes, slices.Index(cur.Lanes, id)), json.RawMessage("null")
	if after != nil {
		target = json.RawMessage(strconv.Quote(*after))
	}
	if sameJSON(before, target) {
		return nil, ErrNothingChanged
	}
	return []Item{{Ref: e.Ref, Op: OpMove, Before: before, After: target}}, nil
}

// moveNode — поля места узла из значения: null — поле убрать, поля нет в значении — оставить. На другой дорожке ряд без
// нового значения снимается: ряды у дорожек свои.
func moveNode(value json.RawMessage, e Edit) ([]Item, error) {
	place, ok := fields(e.Value)
	lane, moved := place.values["lane"]
	if !ok || moved && isEmpty(lane) || slices.ContainsFunc(place.keys, func(k string) bool { return !slices.Contains(placeFields, k) }) {
		return nil, ErrInvalidEdit
	}
	node, _ := fields(value)
	if _, given := place.values["row"]; !given && moved && !sameJSON(node.values["lane"], lane) {
		place.values["row"] = json.RawMessage("null")
	}
	items := []Item{}
	for _, f := range placeFields {
		next, given := place.values[f]
		if !given {
			continue
		}
		now, had := node.values[f]
		switch has := !isEmpty(next); {
		case !has && had:
			items = append(items, Item{Ref: e.Ref, Field: f, Op: OpRemove, Before: now})
		case has && !had:
			items = append(items, Item{Ref: e.Ref, Field: f, Op: OpAdd, After: next})
		case has && !sameJSON(now, next):
			items = append(items, Item{Ref: e.Ref, Field: f, Op: OpChange, Before: now, After: next})
		}
	}
	if len(items) == 0 {
		return nil, ErrNothingChanged
	}
	return items, nil
}

// planUndo — отмена правки: обратные элементы в обратном порядке. Значение каждого элемента сейчас — то, что правка
// оставила, иначе ErrElementChanged: отмена затёрла бы чужое изменение. Удалённый элемент возвращается с прежним id.
func planUndo(slug string, cur Elements, undo []Item) ([]Item, error) {
	if len(undo) == 0 {
		return nil, ErrInvalidEdit
	}
	out := make([]Item, 0, len(undo))
	for i := len(undo) - 1; i >= 0; i-- {
		it, err := inverse(slug, cur, undo[i])
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, nil
}

// inverse — обратный элемент к it на карте cur, если значение элемента сейчас — его after, у перестановки дорожки —
// если её сосед слева сейчас тот, за кем она встала.
func inverse(slug string, cur Elements, it Item) (Item, error) {
	if it.Op == OpMove {
		kind, id, _ := splitAddress(it.Ref, slug)
		at := slices.Index(cur.Lanes, id)
		if kind != "lane" || at < 0 || !sameJSON(neighbour(cur.Lanes, at), it.After) {
			return Item{}, ErrElementChanged
		}
		return Item{Ref: it.Ref, Op: OpMove, Before: it.After, After: it.Before}, nil
	}
	now, has := cur.Values[it.Ref]
	present := has
	if it.Field != "" {
		obj, _ := fields(now)
		now, present = obj.values[it.Field]
	}
	switch {
	case it.Op == OpRemove && !present && (it.Field == "" || has):
		return Item{Ref: it.Ref, Field: it.Field, Op: OpAdd, After: it.Before}, nil
	case it.Op == OpAdd && sameJSON(now, it.After):
		return Item{Ref: it.Ref, Field: it.Field, Op: OpRemove, Before: now}, nil
	case it.Op == OpChange && sameJSON(now, it.After):
		return Item{Ref: it.Ref, Field: it.Field, Op: OpChange, Before: now, After: it.Before}, nil
	}
	return Item{}, ErrElementChanged
}

// planRestore — отмена разбора: элементы, которые ставят карту cur на карту target. Ставить нечего — ErrNothingChanged:
// разбор карту не менял, его отмена — след; карта устойчивая — ErrMapStable.
func planRestore(slug string, cur, target Elements) ([]Item, error) {
	items := Transfer(slug, cur, target)
	switch {
	case len(items) == 0:
		return nil, ErrNothingChanged
	case stable(cur, slug):
		return nil, ErrMapStable
	}
	return items, nil
}

// keepLabels — таблица решений after, где строке без подписи ветки (label) досталась подпись строки таблицы before с
// тем же переходом (to): сначала строки с теми же ячейками, затем первой по порядку; строка before отдаёт подпись
// одной строке. Так правка клиента, который подписей не знает, их не стирает. Подпись встаёт за переход, как в
// схеме; ни одной не досталось — after как есть.
func keepLabels(before, after json.RawMessage) json.RawMessage {
	cur, next := decisionRows(before), decisionRows(after)
	used, matched := make([]bool, len(cur.rows)), make([]bool, len(next.rows))
	carried := false
	for _, exact := range []bool{true, false} {
		for i, row := range next.rows {
			_, own := row.values["label"]
			for j, c := range cur.rows {
				if own || matched[i] || used[j] || !sameJSON(c.values["to"], row.values["to"]) ||
					exact && !sameJSON(c.values["cells"], row.values["cells"]) {
					continue
				}
				used[j], matched[i] = true, true
				if label, ok := c.values["label"]; ok {
					at := row.spans["to"][1]
					next.raw[i] = slices.Concat(next.raw[i][:at], []byte(`,"label":`), label, next.raw[i][at:])
					carried = true
				}
			}
		}
	}
	if !carried {
		return after
	}
	at := next.table.spans["rows"]
	return slices.Concat(after[:at[0]], []byte(":"), list(next.raw), after[at[1]:])
}

// rows — таблица решений объектом и её строки текстом и объектами: строка не объект — объект без полей; таблица не
// объект или строки не список — строк нет.
type rows struct {
	table object
	raw   []json.RawMessage
	rows  []object
}

func decisionRows(table json.RawMessage) rows {
	out := rows{}
	out.table, _ = fields(table)
	if json.Unmarshal(out.table.values["rows"], &out.raw) == nil {
		for _, r := range out.raw {
			row, _ := fields(r)
			out.rows = append(out.rows, row)
		}
	}
	return out
}

// list — список JSON из значений.
func list(values []json.RawMessage) json.RawMessage {
	parts := make([][]byte, len(values))
	for i, v := range values {
		parts[i] = v
	}
	return slices.Concat([]byte("["), bytes.Join(parts, []byte(",")), []byte("]"))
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
	return []Item{{Ref: ref, Field: "links", Op: OpChange, Before: whole.values["links"], After: list(kept)}}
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

// nextName — id нового элемента вида kind без id в адресе: у зоны и коридора — «zN» и «kN» на единицу больше любого в
// адресах used, у дорожки, этапа и канала — имя латиницей, как у утилиты слоя, а занято — с «_2», «_3».
func nextName(slug, kind string, value json.RawMessage, used []string) string {
	if letter, ok := idLetters[kind]; ok {
		top := 0
		for _, ref := range used {
			k, id, _ := splitAddress(ref, slug)
			digits, ok := strings.CutPrefix(id, letter)
			if n, err := strconv.Atoi(digits); k == kind && ok && err == nil && n > top {
				top = n
			}
		}
		return letter + strconv.Itoa(top+1)
	}
	var named struct{ Name string }
	base := kind
	if json.Unmarshal(value, &named) == nil {
		base = cmp.Or(latin(named.Name), kind)
	}
	id := base
	for n := 2; slices.ContainsFunc(used, sameID(slug, kind, id)); n++ {
		id = base + "_" + strconv.Itoa(n)
	}
	return id
}

// latin — имя латиницей по правилу утилиты слоя: строчные, транслит, остальное — «_», не длиннее 24 знаков по границе
// слова.
func latin(name string) string { return latinCut(name, maxLatin) }

// latinCut — имя латиницей, как latin, не длиннее limit знаков по границе слова.
func latinCut(name string, limit int) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if t, ok := translit[r]; ok {
			b.WriteString(t)
			continue
		}
		b.WriteRune(r)
	}
	s := strings.Trim(notLatin.ReplaceAllString(b.String(), "_"), "_")
	if len(s) > limit {
		s = s[:limit]
		if i := strings.LastIndex(s, "_"); i > 0 {
			s = s[:i]
		}
	}
	return s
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

// planConfirm — подтверждение пришедшего в столкновении: каждое место элементов incoming встаёт в их значение после, до
// — значение места сейчас; место, где оно уже стоит, пропускается, ни одно не меняется — ErrNothingChanged. Поля у
// элемента, которого на карте нет, и дорожки для перестановки нет — ErrElementNotFound.
func planConfirm(slug string, cur Elements, incoming []Item) ([]Item, error) {
	if len(incoming) == 0 {
		return nil, ErrInvalidEdit
	}
	out := []Item{}
	for _, it := range incoming {
		now, present, err := placeValue(slug, cur, it)
		_, has := cur.Values[it.Ref]
		switch {
		case err != nil || it.After != nil && !present && it.Field != "" && !has:
			return nil, ErrElementNotFound
		case it.After == nil && present:
			out = append(out, Item{Ref: it.Ref, Field: it.Field, Op: OpRemove, Before: now})
		case it.After == nil || present && sameJSON(now, it.After):
		case it.Op == OpMove:
			out = append(out, Item{Ref: it.Ref, Op: OpMove, Before: now, After: it.After})
		case present:
			out = append(out, Item{Ref: it.Ref, Field: it.Field, Op: OpChange, Before: now, After: it.After})
		default:
			out = append(out, Item{Ref: it.Ref, Field: it.Field, Op: OpAdd, After: it.After})
		}
	}
	if len(out) == 0 {
		return nil, ErrNothingChanged
	}
	return out, nil
}

// placeValue — значение места элемента правки it на карте cur: элемент целиком или его поле, у перестановки дорожки — id
// её соседа слева; false — места нет. Дорожки для перестановки нет — ErrElementNotFound.
func placeValue(slug string, cur Elements, it Item) (json.RawMessage, bool, error) {
	if it.Op == OpMove {
		_, id, _ := splitAddress(it.Ref, slug)
		at := slices.Index(cur.Lanes, id)
		if at < 0 {
			return nil, false, ErrElementNotFound
		}
		return neighbour(cur.Lanes, at), true, nil
	}
	now, present := cur.Values[it.Ref]
	if it.Field != "" {
		obj, _ := fields(now)
		now, present = obj.values[it.Field]
	}
	return now, present, nil
}
