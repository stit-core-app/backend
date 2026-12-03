package exchange

import (
	"bytes"
	"encoding/json"
)

// opChange — изменение значения элемента или поля.
const opChange = "изменение"

// confirmedClaims — правки значений, которыми confirm допущения с элементами items подтверждает его формулировки
// допущения: состояние «подтверждено», подпись by и время at разбора, origin прежний. Элементы без таких формулировок
// правок не дают.
func confirmedClaims(items []ChangeItem, by, at string) []ChangeItem {
	out := []ChangeItem{}
	for _, it := range items {
		var tree any
		dec := json.NewDecoder(bytes.NewReader(it.After))
		dec.UseNumber()
		if dec.Decode(&tree) != nil || !confirmIn(tree, by, at) {
			continue
		}
		// Дерево из разбора JSON с числами json.Number кодируется всегда: ошибки здесь нет.
		if after, err := json.Marshal(tree); err == nil {
			out = append(out, ChangeItem{Ref: it.Ref, Field: it.Field, Op: opChange, Before: it.After, After: after})
		}
	}
	return out
}

// confirmIn подтверждает формулировки допущения в узле JSON и глубже; true — хоть одну.
func confirmIn(node any, by, at string) bool {
	changed := false
	switch n := node.(type) {
	case map[string]any:
		if claim, ok := n["claim"].(map[string]any); ok && claim["state"] == stateAssumed {
			claim["state"], claim["by"], claim["at"] = stateConfirmed, by, at
			changed = true
		}
		for _, child := range n {
			changed = confirmIn(child, by, at) || changed
		}
	case []any:
		for _, child := range n {
			changed = confirmIn(child, by, at) || changed
		}
	}
	return changed
}
