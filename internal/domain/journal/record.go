package journal

import (
	"fmt"
	"slices"
)

// Draft — правка до записи: время строкой, подпись, действие и элементы; номер ставит журнал.
type Draft struct {
	At     string
	By     string
	Action string
	Items  []Item
}

// Record дописывает правку в журнал: номер — следующий, статуса нет — так ложится правка человека и перенос из файлов.
// Правка не по схеме общего контекста — ErrInvalidChange; элемент неразобранной правки меняет только её разбор —
// ErrLocked.
func (j *Journal) Record(d Draft) (Change, error) {
	c := Change{N: j.Version() + 1, At: d.At, By: d.By, Action: d.Action, Refs: []string{}, Items: slices.Clone(d.Items)}
	for _, it := range d.Items {
		if !validItem(it) {
			return Change{}, fmt.Errorf("%w: item %s %s", ErrInvalidChange, it.Op, it.Ref)
		}
		c.Refs = append(c.Refs, it.Ref)
	}
	if bad := invalid(c, c.N, append(slices.Clone(j.Changes), c)); bad != "" {
		return Change{}, fmt.Errorf("%w: %s", ErrInvalidChange, bad)
	}
	locked := j.Locked()
	if slices.ContainsFunc(c.Refs, func(r string) bool { return slices.Contains(locked, r) }) {
		return Change{}, ErrLocked
	}
	j.Changes = append(j.Changes, c)
	return c, nil
}
