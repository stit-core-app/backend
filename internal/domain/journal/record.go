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

// Record дописывает правку в журнал; expected — версия, на которой автор видел карту. Правка, чьи элементы после неё
// меняла другая правка, ложится столкновением: на карту она не встаёт до разбора. Иначе статуса нет — так ложится
// правка человека и перенос из файлов. Правка не по схеме общего контекста — ErrInvalidChange; элемент неразобранной
// правки меняет только её разбор — ErrLocked.
func (j *Journal) Record(d Draft, expected int) (Change, error) {
	c, err := j.draft(d)
	if err != nil {
		return Change{}, err
	}
	locked := j.Locked()
	switch {
	case d.Action != ActionPull && j.Collides(c.Items, expected):
		if d.By == agentAuthor {
			// Разобранное столкновение агента без decided.from не отличить от разобранного допущения.
			return Change{}, fmt.Errorf("%w: a change of the agent collides", ErrInvalidChange)
		}
		c.State = StateCollision
	case slices.ContainsFunc(c.Refs, func(r string) bool { return slices.Contains(locked, r) }):
		return Change{}, ErrLocked
	}
	j.Changes = append(j.Changes, c)
	return c, nil
}

// Decide разбирает неразобранную правку n — столкновение или допущение агента — правкой d — confirm или reject человека
// в конце журнала — и ставит ей статус и разбор. Нет правки n — ErrChangeNotFound; её разобрали — ErrAlreadyDecided; у
// неё нет статуса — ErrNotPending; разбор не confirm или reject или его пишет агент — ErrInvalidChange.
func (j *Journal) Decide(n int, d Draft) (Change, error) {
	if n < 1 || n > len(j.Changes) {
		return Change{}, ErrChangeNotFound
	}
	switch target := j.Changes[n-1]; {
	case target.Decided != nil:
		return Change{}, ErrAlreadyDecided
	case target.State != StateCollision && target.State != StateAssumed:
		return Change{}, ErrNotPending
	case d.By == agentAuthor || d.Action != ActionConfirm && d.Action != ActionReject:
		return Change{}, fmt.Errorf("%w: a decision is confirm or reject of a person", ErrInvalidChange)
	}
	c, err := j.draft(d)
	if err != nil {
		return Change{}, err
	}
	state := StateRejected
	if d.Action == ActionConfirm {
		state = StateConfirmed
	}
	j.Changes = append(j.Changes, c)
	j.Changes[n-1].State, j.Changes[n-1].Decided = state, &Decision{N: c.N, By: d.By, At: d.At}
	return c, nil
}

// draft — правка d с номером после последней: элементы и подпись по схеме общего контекста, иначе ErrInvalidChange.
func (j *Journal) draft(d Draft) (Change, error) {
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
	return c, nil
}
