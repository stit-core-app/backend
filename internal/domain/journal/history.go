package journal

import (
	"slices"

	"git.stit.tech/stit-core-app/backend/pkg/paging"
)

// Selection — отбор правок журнала: статусы (пусто — все правки, и без статуса), адрес элемента правки (пусто — любой),
// порядок — с последних (Desc) или с первых — и страница.
type Selection struct {
	States []string
	Ref    string
	Desc   bool
	Page   paging.Page
}

// Listing — правки журнала по отбору: версия журнала, правки всего журнала по статусам, Matched — сколько правок под
// отбором без учёта страницы, и правки страницы.
type Listing struct {
	Version int
	Counts  Counts
	Matched int
	Changes []Entry
}

// Counts — правки журнала по статусам: неразобранные — допущения и столкновения, разобранные — подтверждено и отклонено.
type Counts struct {
	Assumed    int
	Collisions int
	Confirmed  int
	Rejected   int
}

// Entry — правка листа: правка как есть, From — какой она была до разбора (у разобранной — допущение или столкновение,
// у остальных пусто), Decides — номера правок, которые она разобрала, по порядку журнала.
type Entry struct {
	Change
	From    string
	Decides []int
}

// Pending — неразобранные правки: допущения и столкновения, как у Journal.Pending.
func (c Counts) Pending() int { return c.Assumed + c.Collisions }

func (c *Counts) add(state string) {
	switch state {
	case StateAssumed:
		c.Assumed++
	case StateCollision:
		c.Collisions++
	case StateConfirmed:
		c.Confirmed++
	case StateRejected:
		c.Rejected++
	}
}

// Select — правки журнала по отбору s страницей с первых или с последних, правки всего журнала по статусам и число
// правок под отбором. Разобранная правка знает, какой была до разбора, правка разбора — номера разобранных ею.
func (j *Journal) Select(s Selection) Listing {
	out := Listing{Version: j.Version(), Changes: []Entry{}}
	decides := map[int][]int{}
	matched := []Change{}
	for _, c := range j.Changes {
		out.Counts.add(c.State)
		if c.Decided != nil {
			decides[c.Decided.N] = append(decides[c.Decided.N], c.N)
		}
		if s.matches(c) {
			matched = append(matched, c)
		}
	}
	if s.Desc {
		slices.Reverse(matched)
	}
	out.Matched = len(matched)
	page := s.Page.Normalize()
	for _, c := range matched[min(page.Offset(), len(matched)):min(page.Offset()+page.Size, len(matched))] {
		out.Changes = append(out.Changes, Entry{Change: c, From: priorState(c), Decides: append([]int{}, decides[c.N]...)})
	}
	return out
}

func (s Selection) matches(c Change) bool {
	return (len(s.States) == 0 || slices.Contains(s.States, c.State)) && (s.Ref == "" || slices.Contains(c.Refs, s.Ref))
}

// priorState — какой правка была до разбора: по decided.from, если файл правок его пишет; без него — по автору: правку
// агента разбирают из допущения, правку человека — из столкновения; у неразобранной — пусто.
func priorState(c Change) string {
	switch {
	case c.Decided == nil:
		return ""
	case c.Decided.From != "":
		return c.Decided.From
	case c.By == agentAuthor:
		return StateAssumed
	}
	return StateCollision
}
