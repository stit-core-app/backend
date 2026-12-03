package journal

import "slices"

// collided — была ли правка столкновением: неразобранная — по статусу, разобранная — по тому, какой она была до
// разбора (priorState).
func collided(c Change) bool {
	return c.State == StateCollision || priorState(c) == StateCollision
}

// overlaps — элементы a и b — одно место карты: адреса равны, и у одного поле пусто (элемент целиком) или поля равны.
func overlaps(a, b Item) bool {
	return a.Ref == b.Ref && (a.Field == "" || b.Field == "" || a.Field == b.Field)
}

// rejectsCollision — правка c — reject столкновения: её элементы — след отклонённого, карту она не меняла.
func (j *Journal) rejectsCollision(c Change) bool {
	return c.Action == ActionReject && slices.ContainsFunc(j.Changes, func(d Change) bool {
		return d.Decided != nil && d.Decided.N == c.N && collided(d)
	})
}

// changedMap — правка меняла карту: не столкновение, не reject столкновения и не confirm допущения — его элементы на
// карте уже были, а удалённые в правке не найти.
func (j *Journal) changedMap(c Change) bool {
	return !collided(c) && !j.rejectsCollision(c) && !j.confirmsAssumption(c)
}

// Collides — элементы items, посчитанные на карте версии expected, пересекаются с правкой после неё, которая меняла
// карту: изменить и вернуть (reject, undo) — тоже изменить. Перенос из файлов не в счёт: после вида ложится только
// перенос той же загрузки, его значения в виде уже были.
func (j *Journal) Collides(items []Item, expected int) bool {
	for _, c := range j.Changes[min(max(expected, 0), len(j.Changes)):] {
		if c.Action == ActionPull || !j.changedMap(c) {
			continue
		}
		if slices.ContainsFunc(c.Items, func(x Item) bool {
			return slices.ContainsFunc(items, func(it Item) bool { return overlaps(x, it) })
		}) {
			return true
		}
	}
	return false
}

// Behind — действующая правка места it: последняя из правок, с которых собирается карта сейчас, что его меняла,
// перенос из файлов тоже; nil — его не меняла ни одна.
func (j *Journal) Behind(it Item) *Change {
	for i := len(j.Changes) - 1; i >= 0; i-- {
		if !j.confirmsAssumption(j.Changes[i]) && !j.inert(i) &&
			slices.ContainsFunc(applied(j.Changes[i], j.Version()), func(x Item) bool { return overlaps(x, it) }) {
			c := j.Changes[i]
			return &c
		}
	}
	return nil
}
