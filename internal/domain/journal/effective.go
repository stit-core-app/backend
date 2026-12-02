package journal

import (
	"fmt"
	"slices"
)

// Replay — журнал для правки карты: элементы действующих правок по порядку, адреса всех элементов, какие были в
// журнале, — новый id не берёт ни один из них, — последняя правка автора: её он может отменить (nil — его правок нет),
// и версия журнала.
type Replay struct {
	Items   []Item
	Refs    []string
	Own     *Change
	Version int
}

// LastBy — последняя правка человека by: без статуса, не перенос из файлов и не разбор; nil — такой нет.
func (j *Journal) LastBy(by string) *Change {
	for i := len(j.Changes) - 1; i >= 0; i-- {
		c := j.Changes[i]
		if c.By == by && c.State == "" && !slices.Contains([]string{ActionPull, ActionConfirm, ActionReject}, c.Action) {
			return &c
		}
	}
	return nil
}

// Effective — элементы действующих правок по порядку журнала: с них, начиная с пустой карты, собирается карта. Не
// действуют столкновение, отклонённая правка и reject — карта такая, будто отклонённой правки не было, — и удаление
// элемента в неразобранной правке агента: элемент остаётся, пока человек не подтвердит удаление.
func (j *Journal) Effective() []Item {
	out := []Item{}
	for _, c := range j.Changes {
		if c.State == StateCollision || c.State == StateRejected || c.Action == ActionReject {
			continue
		}
		for _, it := range c.Items {
			if c.State != StateAssumed || it.Op != OpRemove || it.Field != "" {
				out = append(out, it)
			}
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
