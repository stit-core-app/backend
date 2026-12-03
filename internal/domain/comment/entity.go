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

// Request — ключ запроса записи карты slug проекта: ветка, которую он начал или дописал, номер её записи и отпечаток
// тела запроса.
type Request struct {
	ThreadID  string
	ProjectID string
	Slug      string
	RequestID string
	PostN     int
	Hash      string
}

// NewThread — новая открытая ветка n карты slug проекта у адреса ref, поле field (пусто — весь элемент), с первой
// записью post. Ветка не по схеме общего контекста — ErrInvalidPost.
func NewThread(projectID, slug string, n int, ref, field string, post Post) (*Thread, error) {
	r := Record{N: n, Ref: ref, Field: field, State: StateOpen, Posts: []Post{post}}
	if bad := invalid(r); bad != "" {
		return nil, fmt.Errorf("%w: %s", ErrInvalidPost, bad)
	}
	return &Thread{
		ProjectID: projectID, Slug: slug, N: n, Ref: ref, Field: field, State: StateOpen, Posts: r.Posts, Version: 1,
	}, nil
}

// Reply дописывает запись p в конец ветки. Время записи раньше прошлой — время прошлой: записи ветки идут по порядку
// времени, а часы устройств расходятся. Удалённой ветке — ErrThreadNotFound, запись не по схеме — ErrInvalidPost.
func (t *Thread) Reply(p Post) error {
	switch {
	case t.Deleted != nil:
		return ErrThreadNotFound
	case !text(p.By) || !text(p.Text) || moment(p.At).IsZero():
		return fmt.Errorf("%w: post not by the schema", ErrInvalidPost)
	}
	if last := t.Posts[len(t.Posts)-1].At; moment(p.At).Before(moment(last)) {
		p.At = last
	}
	t.Posts = append(t.Posts, p)
	return nil
}

// SetState решает ветку — by: кто и когда — или открывает её снова. Удалённой ветке — ErrThreadNotFound; ветка уже в
// этом состоянии — ErrAlreadyResolved или ErrNotResolved; состояние не из двух или отметка не по схеме — ErrInvalidPost.
func (t *Thread) SetState(state string, by Stamp) error {
	switch {
	case t.Deleted != nil:
		return ErrThreadNotFound
	case state != StateOpen && state != StateResolved:
		return fmt.Errorf("%w: unknown state %q", ErrInvalidPost, state)
	case t.State == StateResolved && state == StateResolved:
		return ErrAlreadyResolved
	case state == t.State:
		return ErrNotResolved
	case state == StateOpen:
		t.State, t.Resolved = StateOpen, nil
		return nil
	case !text(by.By) || moment(by.At).IsZero():
		return fmt.Errorf("%w: resolved stamp not by the schema", ErrInvalidPost)
	}
	t.State, t.Resolved = StateResolved, &by
	return nil
}

// NextN — номер новой ветки карты: следующий за наибольшим среди threads; удалённые — в счёт, их номер не выдаётся
// снова.
func NextN(threads []*Thread) int {
	n := 0
	for _, t := range threads {
		n = max(n, t.N)
	}
	return n + 1
}

// Find — ветка n среди threads; её нет или она удалена — ErrThreadNotFound.
func Find(threads []*Thread, n int) (*Thread, error) {
	i := slices.IndexFunc(threads, func(t *Thread) bool { return t.N == n && t.Deleted == nil })
	if i < 0 {
		return nil, ErrThreadNotFound
	}
	return threads[i], nil
}

// FileOf — файл комментариев карты slug из веток базы: все, кроме удалённых, по номеру.
func FileOf(slug string, threads []*Thread) Document {
	doc := Document{MapRef: "xpm:map:" + slug, Threads: []Record{}}
	for _, t := range threads {
		if t.Deleted == nil {
			doc.Threads = append(doc.Threads, Record{
				N: t.N, Ref: t.Ref, Field: t.Field, State: t.State, Resolved: t.Resolved, Posts: t.Posts,
			})
		}
	}
	slices.SortFunc(doc.Threads, func(a, b Record) int { return cmp.Compare(a.N, b.N) })
	return doc
}

// Delete удаляет ветку: by — кто и когда; удалённая уходит из листа и файла, её номер не выдаётся снова. Уже удалённой —
// ErrThreadNotFound, отметка не по схеме — ErrInvalidPost.
func (t *Thread) Delete(by Stamp) error {
	switch {
	case t.Deleted != nil:
		return ErrThreadNotFound
	case !text(by.By) || moment(by.At).IsZero():
		return fmt.Errorf("%w: deleted stamp not by the schema", ErrInvalidPost)
	}
	t.Deleted = &by
	return nil
}

// Head — сводка веток карты для опроса кабинета: открытые, кроме удалённых, и время последней перемены любой ветки
// карты, и удалённой (nil — веток нет).
type Head struct {
	Open      int
	ChangedAt *time.Time
}

// HeadOf — сводка веток threads.
func HeadOf(threads []*Thread) Head {
	h := Head{}
	for _, t := range threads {
		if t.Deleted == nil && t.State == StateOpen {
			h.Open++
		}
		if h.ChangedAt == nil || t.UpdatedAt.After(*h.ChangedAt) {
			at := t.UpdatedAt
			h.ChangedAt = &at
		}
	}
	return h
}
