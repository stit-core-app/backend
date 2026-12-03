package comment

import (
	"cmp"
	"fmt"
	"slices"
	"time"
)

// Thread — ветка комментариев карты slug проекта: номер в карте, адрес элемента и поле (пусто — весь элемент),
// состояние, кто решил — только у решённой — и записи по порядку. Deleted — кто и когда удалил: такая ветка в файл не
// попадает и в листе её нет.
type Thread struct {
	ID        string
	ProjectID string
	Slug      string
	N         int
	Ref       string
	Field     string
	State     string
	Resolved  *Stamp
	Posts     []Post
	Deleted   *Stamp
	Version   int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Post — запись ветки: подпись человека или «агент», время строкой RFC 3339, как в файле, и текст.
type Post struct {
	By   string
	At   string
	Text string
}

// Stamp — кто и когда: подпись и время строкой RFC 3339.
type Stamp struct {
	By string
	At string
}

// Document — файл комментариев карты: адрес карты и ветки по порядку файла.
type Document struct {
	MapRef  string
	Threads []Record
}

// Record — ветка в файле комментариев.
type Record struct {
	N        int
	Ref      string
	Field    string
	State    string
	Resolved *Stamp
	Posts    []Post
}

// LoadThread — ветка карты slug проекта из записи файла: номер, адрес, поле, состояние и записи — как в файле. Запись
// не по схеме общего контекста — ErrInvalidThread.
func LoadThread(projectID, slug string, r Record) (*Thread, error) {
	if bad := invalid(r); bad != "" {
		return nil, fmt.Errorf("%w: comment %d: %s", ErrInvalidThread, r.N, bad)
	}
	t := &Thread{
		ProjectID: projectID, Slug: slug, N: r.N, Ref: r.Ref, Field: r.Field, State: r.State, Posts: slices.Clone(r.Posts),
		Version: 1,
	}
	if r.Resolved != nil {
		resolved := *r.Resolved
		t.Resolved = &resolved
	}
	return t, nil
}

// LoadThreads — ветки карты slug проекта из файла комментариев doc по порядку файла. Файл другой карты, повтор номера
// или ветка не по схеме — ErrInvalidThread.
func LoadThreads(projectID, slug string, doc Document) ([]*Thread, error) {
	if doc.MapRef != "xpm:map:"+slug {
		return nil, fmt.Errorf("%w: the file is about %s", ErrInvalidThread, doc.MapRef)
	}
	out := make([]*Thread, 0, len(doc.Threads))
	seen := map[int]bool{}
	for _, r := range doc.Threads {
		if seen[r.N] {
			return nil, fmt.Errorf("%w: comment %d twice", ErrInvalidThread, r.N)
		}
		seen[r.N] = true
		t, err := LoadThread(projectID, slug, r)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// Selection — отбор веток карты: адрес элемента и состояние; пусто — любые.
type Selection struct {
	Ref   string
	State string
}

// Listing — ветки карты под отбором: сначала открытые, потом решённые, внутри — по номеру; Open и Resolved — все ветки
// карты без отбора. Удалённых нет нигде.
type Listing struct {
	Open     int
	Resolved int
	Threads  []*Thread
}

// Select — ветки threads под отбором s со счётчиками всех веток.
func Select(threads []*Thread, s Selection) Listing {
	out := Listing{Threads: []*Thread{}}
	for _, t := range threads {
		if t.Deleted != nil {
			continue
		}
		if t.State == StateResolved {
			out.Resolved++
		} else {
			out.Open++
		}
		if (s.Ref == "" || t.Ref == s.Ref) && (s.State == "" || t.State == s.State) {
			out.Threads = append(out.Threads, t)
		}
	}
	slices.SortStableFunc(out.Threads, func(a, b *Thread) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.N, b.N))
	})
	return out
}

// rank — место ветки в листе: открытые раньше решённых.
func rank(t *Thread) int {
	if t.State == StateResolved {
		return 1
	}
	return 0
}
