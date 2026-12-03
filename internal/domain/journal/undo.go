package journal

import "slices"

// Reopen — отмена u, уже записанная в журнал, отменила разбор: разобранная им правка снова неразобранная — прежний
// статус, разбора нет. Возвращает её; nil — u отменила не разбор. Статуса у разбора и его отмены нет: «отклонено» у
// разбора схема слоя держит только за confirm и reject в decided.n, — поэтому карту они не ведут по журналу (inert).
func (j *Journal) Reopen(u Change) *Change {
	k := j.lastOwn(u.By, u.N-1)
	if u.Action != ActionUndo || k < 0 {
		return nil
	}
	i := j.decisionOf(j.Changes[k].N)
	if i < 0 {
		return nil
	}
	j.Changes[i].State, j.Changes[i].Decided = priorState(j.Changes[i]), nil
	c := j.Changes[i]
	return &c
}

// Undone — элементы действующих правок, какими они станут после отмены разбора c: разобранная им правка снова
// неразобранная, сам он карту не ведёт; nil — c не разбор, который действует.
func (j *Journal) Undone(c *Change) []Item {
	if c == nil {
		return nil
	}
	i := j.decisionOf(c.N)
	if i < 0 {
		return nil
	}
	k := &Journal{Changes: slices.Clone(j.Changes)}
	k.Changes[i].State, k.Changes[i].Decided = priorState(k.Changes[i]), nil
	return k.Effective()
}

// decisionOf — номер в Changes правки, которую разобрала правка n; -1 — n ничего не разбирала.
func (j *Journal) decisionOf(n int) int {
	return slices.IndexFunc(j.Changes, func(d Change) bool { return d.Decided != nil && d.Decided.N == n })
}

// inert — правка i карту не ведёт: разбор, который отменили, — разобранной им правки больше нет, — и его отмена:
// карту после отмены ставит статус разобранной правки. Вид на версии между разбором и отменой собирается так же:
// статуса, какой был до отмены, журнал не хранит.
func (j *Journal) inert(i int) bool {
	c := j.Changes[i]
	if c.Action == ActionUndo {
		k := j.lastOwn(c.By, i)
		return k >= 0 && j.undone(j.Changes[k])
	}
	return j.undone(c)
}

// undone — c — разбор, который отменили: confirm или reject, которым не разобрана ни одна правка.
func (j *Journal) undone(c Change) bool {
	return (c.Action == ActionConfirm || c.Action == ActionReject) && j.decisionOf(c.N) < 0
}
