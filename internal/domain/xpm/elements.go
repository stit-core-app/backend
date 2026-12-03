package xpm

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
)

// Виды изменения элемента карты — как у элемента правки журнала.
const (
	OpAdd    = "добавление"
	OpChange = "изменение"
	OpRemove = "удаление"
	OpMove   = "перестановка"
)

// Item — изменение элемента карты: адрес, поле первого уровня (пусто — элемент целиком), вид и значения до и после —
// JSON по схеме слоя, nil — значения нет; у перестановки — id соседа слева строкой, null — первое место.
type Item struct {
	Ref    string
	Field  string
	Op     string
	Before json.RawMessage
	After  json.RawMessage
}

// Elements — карта по элементам с адресом: значение каждого — JSON по схеме слоя, адреса — по порядку файла, дорожки —
// сверху вниз. Элемент «карта» — паспорт с линиями и легендой: своих адресов у них нет.
type Elements struct {
	Values map[string]json.RawMessage
	Refs   []string
	Lanes  []string
}

// Explains — карта to по данным та же, что from: значения элементов и порядок дорожек; порядок остальных списков
// берут из файла, его не сверяют.
func (from Elements) Explains(to Elements) bool {
	if len(from.Values) != len(to.Values) || !slices.Equal(from.Lanes, to.Lanes) {
		return false
	}
	for ref, v := range from.Values {
		if w, ok := to.Values[ref]; !ok || !sameJSON(v, w) {
			return false
		}
	}
	return true
}

// Transfer — перенос из файлов (pull): чем карта to отличается от карты from, собранной из журнала. Записи —
// удаления, добавления в порядке файла, изменения полей, перестановки дорожек; порядок дорожек — смысловой, его
// переносят наименьшим числом перестановок. Пусто — журнал объясняет карту.
func Transfer(slug string, from, to Elements) []Item {
	items := []Item{}
	for _, ref := range from.Refs {
		if _, ok := to.Values[ref]; !ok {
			items = append(items, Item{Ref: ref, Op: OpRemove, Before: from.Values[ref]})
		}
	}
	for _, ref := range to.Refs {
		if _, ok := from.Values[ref]; !ok {
			items = append(items, Item{Ref: ref, Op: OpAdd, After: to.Values[ref]})
		}
	}
	for _, ref := range to.Refs {
		if before, ok := from.Values[ref]; ok {
			items = append(items, fieldChanges(ref, before, to.Values[ref])...)
		}
	}
	return append(items, laneMoves(slug, from.Lanes, to.Lanes)...)
}

// fieldChanges — изменения полей первого уровня элемента: изменённое, добавленное и убранное поле; ключи — в порядке
// нового значения, убранные — в порядке старого. Значение не объект — изменение элемента целиком.
func fieldChanges(ref string, before, after json.RawMessage) []Item {
	if sameJSON(before, after) {
		return nil
	}
	old, okOld := fields(before)
	cur, okCur := fields(after)
	if !okOld || !okCur {
		return []Item{{Ref: ref, Op: OpChange, Before: before, After: after}}
	}
	out := []Item{}
	for _, k := range cur.keys {
		switch v, had := old.values[k]; {
		case !had:
			out = append(out, Item{Ref: ref, Field: k, Op: OpAdd, After: cur.values[k]})
		case !sameJSON(v, cur.values[k]):
			out = append(out, Item{Ref: ref, Field: k, Op: OpChange, Before: v, After: cur.values[k]})
		}
	}
	for _, k := range old.keys {
		if _, has := cur.values[k]; !has {
			out = append(out, Item{Ref: ref, Field: k, Op: OpRemove, Before: old.values[k]})
		}
	}
	return out
}

// laneMoves — перестановки дорожек от порядка журнала к порядку файla: убранные уходят, новые встают в конец в порядке
// файла; на месте остаются дорожки наибольшей общей подпоследовательности, из равных — где меньше новых, затем — где
// раньше стоят дорожки файла. Остальные переставляют сверху вниз по файлу за соседа слева в файле.
func laneMoves(slug string, journal, file []string) []Item {
	cur := slices.DeleteFunc(slices.Clone(journal), func(id string) bool { return !slices.Contains(file, id) })
	for _, id := range file {
		if !slices.Contains(journal, id) {
			cur = append(cur, id)
		}
	}
	stay := common(cur, file, func(id string) bool { return !slices.Contains(journal, id) })
	out := []Item{}
	for i, id := range file {
		if stay[id] {
			continue
		}
		at := slices.Index(cur, id)
		before := neighbour(cur, at)
		cur = slices.Delete(cur, at, at+1)
		pos := 0
		if i > 0 {
			pos = slices.Index(cur, file[i-1]) + 1
		}
		cur = slices.Insert(cur, pos, id)
		out = append(out, Item{Ref: "xpm:lane:" + slug + "/" + id, Op: OpMove, Before: before, After: neighbour(cur, pos)})
	}
	return out
}

// neighbour — id соседа слева места at строкой JSON, у первого места — null.
func neighbour(order []string, at int) json.RawMessage {
	if at == 0 {
		return json.RawMessage("null")
	}
	return json.RawMessage(strconv.Quote(order[at-1]))
}

// common — дорожки общей подпоследовательности порядков cur и file, которые остаются на месте: самой длинной, из
// равных — где меньше новых (fresh), затем — где раньше стоят дорожки file.
func common(cur, file []string, fresh func(id string) bool) map[string]bool {
	type score struct{ n, fresh int }
	better := func(x, y score) bool { return x.n > y.n || x.n == y.n && x.fresh < y.fresh }
	take := func(next score, id string) score {
		next.n++
		if fresh(id) {
			next.fresh++
		}
		return next
	}
	dp := make([][]score, len(cur)+1)
	for i := range dp {
		dp[i] = make([]score, len(file)+1)
	}
	for i := len(cur) - 1; i >= 0; i-- {
		for j := len(file) - 1; j >= 0; j-- {
			best := dp[i+1][j]
			if better(dp[i][j+1], best) {
				best = dp[i][j+1]
			}
			if cur[i] == file[j] && !better(best, take(dp[i+1][j+1], cur[i])) {
				best = take(dp[i+1][j+1], cur[i])
			}
			dp[i][j] = best
		}
	}
	out := map[string]bool{}
	for i, j := 0, 0; i < len(cur) && j < len(file); {
		switch {
		case cur[i] == file[j] && take(dp[i+1][j+1], cur[i]) == dp[i][j]:
			out[cur[i]] = true
			i, j = i+1, j+1
		case dp[i+1][j] == dp[i][j]:
			i++
		default:
			j++
		}
	}
	return out
}

type object struct {
	keys   []string
	values map[string]json.RawMessage
	spans  map[string][2]int64 // место значения в тексте объекта: от конца ключа до конца значения
}

// fields — ключи объекта JSON в порядке текста, их значения и места значений в тексте; не объект — false.
func fields(data json.RawMessage) (object, bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return object{}, false
	}
	o := object{values: map[string]json.RawMessage{}, spans: map[string][2]int64{}}
	for dec.More() {
		t, err := dec.Token()
		start := dec.InputOffset()
		var v json.RawMessage
		if err != nil || dec.Decode(&v) != nil {
			return object{}, false
		}
		k, _ := t.(string)
		o.keys, o.values[k], o.spans[k] = append(o.keys, k), v, [2]int64{start, dec.InputOffset()}
	}
	return o, true
}

// sameJSON — значения JSON равны по данным: порядок ключей и запись чисел не важны.
func sameJSON(a, b json.RawMessage) bool {
	var va, vb any
	return json.Unmarshal(a, &va) == nil && json.Unmarshal(b, &vb) == nil && reflect.DeepEqual(va, vb)
}

// Rebuilt — карта, собранная из журнала, и число элементов правок, которые в неё не встали: такую карту журнал не
// объясняет, её доводит перенос.
type Rebuilt struct {
	Elements Elements
	Skipped  int
}
