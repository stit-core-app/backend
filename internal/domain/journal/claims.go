package journal

import (
	"bytes"
	"encoding/json"
)

// confirmClaims — значение v, где формулировки допущения подтверждены разбором d: состояние «подтверждено», подпись и
// время разбора, origin прежний. Формулировок допущения нет — v как есть.
func confirmClaims(v json.RawMessage, d Decision) json.RawMessage {
	var tree any
	dec := json.NewDecoder(bytes.NewReader(v))
	dec.UseNumber()
	if dec.Decode(&tree) != nil || !confirmIn(tree, d.By, d.At) {
		return v
	}
	// Дерево из разбора JSON с числами json.Number кодируется всегда: ошибки здесь нет.
	if out, err := json.Marshal(tree); err == nil {
		v = out
	}
	return v
}

// confirmIn подтверждает формулировки допущения в узле JSON и глубже; true — хоть одну.
func confirmIn(node any, by, at string) bool {
	changed := false
	switch n := node.(type) {
	case map[string]any:
		if claim, ok := n["claim"].(map[string]any); ok && claim["state"] == StateAssumed {
			claim["state"], claim["by"], claim["at"] = StateConfirmed, by, at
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
