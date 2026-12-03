package journal

import (
	"fmt"
	"slices"
)

// Replay — журнал для правки карты: элементы действующих правок по порядку, адреса всех элементов, какие были в
// журнале, — новый id не берёт ни один из них, — последняя правка автора: её он может отменить (nil — нечего), у
// своего разбора — элементы действующих правок после его отмены (Undone), версия журнала и элементы, с которых
// собирается карта, какой её видел автор (nil — он видел последнюю версию).
type Replay struct {
	Items   []Item
	Refs    []string
	Own     *Change
	Restore []Item
	Version int
	View    []Item
}

// LastBy — последняя своя правка человека by, разбор тоже: её он может отменить. Разбор, который отменили, и его
// отмену не отменяют — nil, как и без своих правок.
func (j *Journal) LastBy(by string) *Change {
	i := j.lastOwn(by, len(j.Changes))
	if i < 0 || j.inert(i) {
		return nil
	}
	c := j.Changes[i]
	return &c
}

// lastOwn — номер в Changes последней своей правки by среди первых end: без статуса и не перенос из файлов; -1 — такой
// нет.
func (j *Journal) lastOwn(by string, end int) int {
	for i := end - 1; i >= 0; i-- {
		if c := j.Changes[i]; c.By == by && c.State == "" && c.Action != ActionPull {
			return i
		}
	}
	return -1
}

// Effective — элементы действующих правок по порядку журнала: с них, начиная с пустой карты, собирается карта.
func (j *Journal) Effective() []Item { return j.EffectiveAt(j.Version()) }

// EffectiveAt — элементы правок, действующих на версии at, по порядку журнала: карта, какой её видели на этой версии.
func (j *Journal) EffectiveAt(at int) []Item {
	out := []Item{}
	for i, c := range j.Changes[:min(max(at, 0), len(j.Changes))] {
		if !j.confirmsAssumption(c) && !j.inert(i) {
			out = append(out, applied(c, at)...)
		}
	}
	return out
}

// confirmsAssumption — правка c — confirm допущения агента: её элементы — след, после неё допущение действует само,
// удаления тоже.
func (j *Journal) confirmsAssumption(c Change) bool {
	return c.Action == ActionConfirm && slices.ContainsFunc(j.Changes, func(d Change) bool {
		return d.Decided != nil && d.Decided.N == c.N && priorState(d) == StateAssumed
	})
}

// applied — элементы правки c, действующие на версии at. Не действуют столкновение — его значение ставит правка
// confirm, — reject и правка, отклонённая до at: карта такая, будто её не было. Удаление элемента правкой агента, не
// подтверждённой до at, не действует: элемент остаётся, пока человек не подтвердит удаление. У допущения, подтверждённого
// до at, формулировки допущения — подтверждённые разбором.
func applied(c Change, at int) []Item {
	// Правку агента, разобранную после at, на версии at ещё ждал разбор.
	waiting := c.State == StateAssumed || c.Decided != nil && c.Decided.N > at
	if collided(c) || c.Action == ActionReject || !waiting && c.State == StateRejected {
		return nil
	}
	confirmed := !waiting && c.State == StateConfirmed && c.Decided != nil
	out := []Item{}
	for _, it := range c.Items {
		if confirmed {
			it.After = confirmClaims(it.After, *c.Decided)
		}
		if !waiting || it.Op != OpRemove || it.Field != "" {
			out = append(out, it)
		}
	}
	return out
}

// Refs — адреса элементов всех правок журнала без повторов, по порядку: и удалённых, и отклонённых.
func (j *Journal) Refs() []string {
	out := []string{}
	for _, c := range j.Changes {
		for _, r := range c.Refs {
			if !slices.Contains(out, r) {
				out = append(out, r)
			}
		}
	}
	return out
}

// withItems — элементы правок из базы без них берут из файла правок журнала: файл держит все правки журнала по
// порядку. Файл с другими правками — ErrInvalidJournal.
func withItems(j *Journal, codec JournalCodec) error {
	if !slices.ContainsFunc(j.Changes, func(c Change) bool { return len(c.Items) == 0 }) {
		return nil
	}
	doc, err := codec.Parse(j.Source)
	if err != nil {
		return err
	}
	if len(doc.Changes) != len(j.Changes) {
		return fmt.Errorf("%w: %d changes in the file, %d in the base", ErrInvalidJournal, len(doc.Changes), len(j.Changes))
	}
	for i := range j.Changes {
		if len(j.Changes[i].Items) == 0 {
			j.Changes[i].Items = doc.Changes[i].Items
		}
	}
	return nil
}
