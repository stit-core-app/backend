package comment_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/comment"
)

const at = "2026-11-29T14:05:00+03:00"

// record — открытая ветка элемента с вопросом и ответом.
func record(n int) comment.Record {
	return comment.Record{N: n, Ref: "xpm:point:clinic/1", State: comment.StateOpen, Posts: []comment.Post{
		{By: "агент", At: at, Text: "Кто звонит пациенту?"},
		{By: "аналитик студии", At: "2026-11-29T15:00:00.5Z", Text: "Колл-центр"},
	}}
}

// Ветка из файла — как в файле: номер, адрес, поле, состояние, кто решил и записи; копии, а не ссылки на запись.
func TestLoadThread(t *testing.T) {
	t.Parallel()
	r := record(3)
	r.Field, r.State, r.Resolved = "name", comment.StateResolved, &comment.Stamp{By: "аналитик студии", At: at}

	got, err := comment.LoadThread("p1", "clinic", r)

	require.NoError(t, err)
	require.Equal(t, &comment.Thread{
		ProjectID: "p1", Slug: "clinic", N: 3, Ref: "xpm:point:clinic/1", Field: "name", State: comment.StateResolved,
		Resolved: &comment.Stamp{By: "аналитик студии", At: at}, Posts: r.Posts, Version: 1,
	}, got)
	r.Posts[0].Text, r.Resolved.By = "другое", "другой"
	require.Equal(t, "Кто звонит пациенту?", got.Posts[0].Text, "the thread does not share posts with the record")
	require.Equal(t, "аналитик студии", got.Resolved.By, "the thread does not share the stamp with the record")

	same := record(1)
	same.Posts[1].At = same.Posts[0].At
	_, err = comment.LoadThread("p1", "clinic", same)
	require.NoError(t, err, "posts of the same moment are in order")
}

// Ветка не по схеме общего контекста — ErrInvalidThread.
func TestLoadThread_Invalid(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		edit func(r *comment.Record)
	}{
		{"number below 1", func(r *comment.Record) { r.N = 0 }},
		{"ref not by the schema", func(r *comment.Record) { r.Ref = "point 1" }},
		{"field not by the schema", func(r *comment.Record) { r.Field = "Name" }},
		{"unknown state", func(r *comment.Record) { r.State = "закрыт" }},
		{"resolved without a stamp", func(r *comment.Record) { r.State = comment.StateResolved }},
		{"open with a stamp", func(r *comment.Record) { r.Resolved = &comment.Stamp{By: "агент", At: at} }},
		{"stamp without a signature", func(r *comment.Record) {
			r.State, r.Resolved = comment.StateResolved, &comment.Stamp{By: " ", At: at}
		}},
		{"stamp without a time", func(r *comment.Record) {
			r.State, r.Resolved = comment.StateResolved, &comment.Stamp{By: "агент", At: "вчера"}
		}},
		{"no posts", func(r *comment.Record) { r.Posts = nil }},
		{"post without a signature", func(r *comment.Record) { r.Posts[1].By = "" }},
		{"post with NUL", func(r *comment.Record) { r.Posts[1].Text = "a\x00b" }},
		{"post of blanks", func(r *comment.Record) { r.Posts[0].Text = " \t\n" }},
		{"post time without a zone", func(r *comment.Record) { r.Posts[1].At = "2026-11-29T15:00:00" }},
		{"first post time not a time", func(r *comment.Record) { r.Posts[0].At = "вчера" }},
		{"post time with a comma Go would read", func(r *comment.Record) { r.Posts[0].At = "2026-11-29T14:05:00,5+03:00" }},
		{"post time of a day that does not exist", func(r *comment.Record) { r.Posts[1].At = "2026-02-30T15:00:00Z" }},
		{"posts out of time order", func(r *comment.Record) { r.Posts[1].At = "2026-11-29T14:04:59+03:00" }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := record(1)
			tc.edit(&r)
			_, err := comment.LoadThread("p1", "clinic", r)
			require.ErrorIs(t, err, comment.ErrInvalidThread)
		})
	}
}

// Ветки файла — по порядку файла; файл другой карты, повтор номера или ветка не по схеме — ErrInvalidThread.
func TestLoadThreads(t *testing.T) {
	t.Parallel()
	doc := comment.Document{MapRef: "xpm:map:clinic", Threads: []comment.Record{record(4), record(2)}}

	got, err := comment.LoadThreads("p1", "clinic", doc)

	require.NoError(t, err)
	require.Equal(t, []int{4, 2}, []int{got[0].N, got[1].N})
	empty, err := comment.LoadThreads("p1", "clinic", comment.Document{MapRef: "xpm:map:clinic"})
	require.NoError(t, err)
	require.Empty(t, empty)
	require.NotNil(t, empty)

	bad := record(5)
	bad.Posts = nil
	for name, d := range map[string]comment.Document{
		"another map":    {MapRef: "xpm:map:atlas", Threads: []comment.Record{record(1)}},
		"number twice":   {MapRef: "xpm:map:clinic", Threads: []comment.Record{record(1), record(1)}},
		"invalid thread": {MapRef: "xpm:map:clinic", Threads: []comment.Record{record(1), bad}},
	} {
		_, err := comment.LoadThreads("p1", "clinic", d)
		require.ErrorIs(t, err, comment.ErrInvalidThread, name)
	}
}

// Лист — сначала открытые, потом решённые, внутри — по номеру; отбор по адресу и состоянию; счётчики — все ветки карты
// без отбора; удалённых нет ни в листе, ни в счётчиках.
func TestSelect(t *testing.T) {
	t.Parallel()
	thread := func(n int, ref, state string) *comment.Thread {
		return &comment.Thread{N: n, Ref: ref, State: state}
	}
	point, lane := "xpm:point:clinic/1", "xpm:lane:clinic/patient"
	deleted := thread(2, point, comment.StateOpen)
	deleted.Deleted = &comment.Stamp{By: "агент", At: at}
	threads := []*comment.Thread{
		thread(5, point, comment.StateResolved), thread(4, lane, comment.StateOpen), deleted,
		thread(1, point, comment.StateOpen), thread(3, point, comment.StateResolved), thread(6, lane, comment.StateOpen),
	}
	numbers := func(l comment.Listing) []int {
		out := []int{}
		for _, t := range l.Threads {
			out = append(out, t.N)
		}
		return out
	}

	all := comment.Select(threads, comment.Selection{})
	require.Equal(t, []int{1, 4, 6, 3, 5}, numbers(all))
	require.Equal(t, []int{3, 2}, []int{all.Open, all.Resolved})

	byRef := comment.Select(threads, comment.Selection{Ref: point})
	require.Equal(t, []int{1, 3, 5}, numbers(byRef))
	require.Equal(t, []int{3, 2}, []int{byRef.Open, byRef.Resolved}, "counts ignore the selection")
	require.Equal(t, []int{3, 5}, numbers(comment.Select(threads, comment.Selection{Ref: point, State: comment.StateResolved})))
	require.Equal(t, []int{1, 4, 6}, numbers(comment.Select(threads, comment.Selection{State: comment.StateOpen})))

	none := comment.Select(nil, comment.Selection{})
	require.NotNil(t, none.Threads)
	require.Empty(t, none.Threads)
}

// Новая ветка — открытая, версия 1, запись как есть; не по схеме — ErrInvalidPost.
func TestNewThread(t *testing.T) {
	t.Parallel()
	post := comment.Post{By: "агент", At: at, Text: "Кто звонит?"}

	got, err := comment.NewThread("p1", "clinic", 4, "xpm:point:clinic/1", "name", post)

	require.NoError(t, err)
	require.Equal(t, &comment.Thread{
		ProjectID: "p1", Slug: "clinic", N: 4, Ref: "xpm:point:clinic/1", Field: "name", State: comment.StateOpen,
		Posts: []comment.Post{post}, Version: 1,
	}, got)
	for name, edit := range map[string]func(p *comment.Post) (string, string){
		"blank text":   func(p *comment.Post) (string, string) { p.Text = " "; return "xpm:map:clinic", "" },
		"no signature": func(p *comment.Post) (string, string) { p.By = ""; return "xpm:map:clinic", "" },
		"bad ref":      func(*comment.Post) (string, string) { return "point 1", "" },
		"bad field":    func(*comment.Post) (string, string) { return "xpm:map:clinic", "Name" },
	} {
		p := post
		ref, field := edit(&p)
		_, err := comment.NewThread("p1", "clinic", 1, ref, field, p)
		require.ErrorIs(t, err, comment.ErrInvalidPost, name)
	}
}

// Ответ — в конец ветки; время раньше прошлой записи — время прошлой; удалённой ветке — ErrThreadNotFound, запись не
// по схеме — ErrInvalidPost, ветка не меняется.
func TestThread_Reply(t *testing.T) {
	t.Parallel()
	th, err := comment.LoadThread("p1", "clinic", record(1))
	require.NoError(t, err)

	require.NoError(t, th.Reply(comment.Post{By: "Аналитик", At: "2026-11-29T19:00:00+03:00", Text: "Позже"}))
	require.NoError(t, th.Reply(comment.Post{By: "агент", At: "2026-11-29T18:00:00+03:00", Text: "Часы отстают"}))

	require.Equal(t, []string{"2026-11-29T19:00:00+03:00", "2026-11-29T19:00:00+03:00"}, []string{th.Posts[2].At, th.Posts[3].At})
	require.Equal(t, "Часы отстают", th.Posts[3].Text)
	for name, p := range map[string]comment.Post{
		"blank":     {By: "агент", At: at, Text: " "},
		"no author": {At: at, Text: "?"},
		"no time":   {By: "агент", At: "вчера", Text: "?"},
	} {
		require.ErrorIs(t, th.Reply(p), comment.ErrInvalidPost, name)
	}
	require.Len(t, th.Posts, 4)
	th.Deleted = &comment.Stamp{By: "агент", At: at}
	require.ErrorIs(t, th.Reply(comment.Post{By: "агент", At: at, Text: "?"}), comment.ErrThreadNotFound)
}

// Решить — отметка кто и когда; открыть снова — без отметки; уже в этом состоянии — ErrAlreadyResolved или
// ErrNotResolved; состояние не из двух или отметка не по схеме — ErrInvalidPost; удалённой — ErrThreadNotFound.
func TestThread_SetState(t *testing.T) {
	t.Parallel()
	th, err := comment.LoadThread("p1", "clinic", record(1))
	require.NoError(t, err)
	stamp := comment.Stamp{By: "Аналитик", At: at}

	require.ErrorIs(t, th.SetState(comment.StateOpen, stamp), comment.ErrNotResolved)
	require.ErrorIs(t, th.SetState("закрыт", stamp), comment.ErrInvalidPost)
	require.ErrorIs(t, th.SetState(comment.StateResolved, comment.Stamp{By: " ", At: at}), comment.ErrInvalidPost)
	require.ErrorIs(t, th.SetState(comment.StateResolved, comment.Stamp{By: "Аналитик", At: "вчера"}), comment.ErrInvalidPost)
	require.Equal(t, comment.StateOpen, th.State)
	require.NoError(t, th.SetState(comment.StateResolved, stamp))
	require.Equal(t, comment.StateResolved, th.State)
	require.Equal(t, &stamp, th.Resolved)
	require.ErrorIs(t, th.SetState(comment.StateResolved, stamp), comment.ErrAlreadyResolved)
	require.NoError(t, th.SetState(comment.StateOpen, comment.Stamp{}))
	require.Equal(t, comment.StateOpen, th.State)
	require.Nil(t, th.Resolved)
	th.Deleted = &stamp
	require.ErrorIs(t, th.SetState(comment.StateResolved, stamp), comment.ErrThreadNotFound)
}

// Номер новой ветки — за наибольшим, и удалённой; ветка по номеру — кроме удалённой; файл — живые ветки по номеру.
func TestNextN_Find_FileOf(t *testing.T) {
	t.Parallel()
	deleted := &comment.Thread{N: 5, Ref: "xpm:map:clinic", State: comment.StateOpen, Deleted: &comment.Stamp{By: "агент", At: at}}
	resolved := &comment.Thread{
		N: 3, Ref: "xpm:point:clinic/1", Field: "name", State: comment.StateResolved, Resolved: &comment.Stamp{By: "агент", At: at},
		Posts: []comment.Post{{By: "агент", At: at, Text: "?"}},
	}
	open := &comment.Thread{N: 1, Ref: "xpm:map:clinic", State: comment.StateOpen, Posts: []comment.Post{{By: "агент", At: at, Text: "!"}}}
	threads := []*comment.Thread{resolved, deleted, open}

	require.Equal(t, 1, comment.NextN(nil))
	require.Equal(t, 6, comment.NextN(threads))
	got, err := comment.Find(threads, 3)
	require.NoError(t, err)
	require.Same(t, resolved, got)
	for _, n := range []int{5, 2} {
		_, err := comment.Find(threads, n)
		require.ErrorIs(t, err, comment.ErrThreadNotFound)
	}
	require.Equal(t, comment.Document{MapRef: "xpm:map:clinic", Threads: []comment.Record{
		{N: 1, Ref: "xpm:map:clinic", State: comment.StateOpen, Posts: open.Posts},
		{N: 3, Ref: "xpm:point:clinic/1", Field: "name", State: comment.StateResolved, Resolved: resolved.Resolved, Posts: resolved.Posts},
	}}, comment.FileOf("clinic", threads))
	require.Equal(t, comment.Document{MapRef: "xpm:map:clinic", Threads: []comment.Record{}}, comment.FileOf("clinic", []*comment.Thread{deleted}))
}

// Удалить — отметка кто и когда; уже удалённую — ErrThreadNotFound, отметка не по схеме — ErrInvalidPost, ветка не
// меняется.
func TestThread_Delete(t *testing.T) {
	t.Parallel()
	th, err := comment.LoadThread("p1", "clinic", record(1))
	require.NoError(t, err)
	stamp := comment.Stamp{By: "Аналитик", At: at}

	require.ErrorIs(t, th.Delete(comment.Stamp{By: " ", At: at}), comment.ErrInvalidPost)
	require.ErrorIs(t, th.Delete(comment.Stamp{By: "Аналитик", At: "вчера"}), comment.ErrInvalidPost)
	require.Nil(t, th.Deleted)
	require.NoError(t, th.Delete(stamp))
	require.Equal(t, &stamp, th.Deleted)
	require.ErrorIs(t, th.Delete(stamp), comment.ErrThreadNotFound)
}

// Сводка для опроса: открытые — кроме решённых и удалённых; время — последней перемены любой ветки, и удалённой;
// веток нет — времени нет.
func TestHeadOf(t *testing.T) {
	t.Parallel()
	first := time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC)
	threads := []*comment.Thread{
		{N: 1, State: comment.StateOpen, UpdatedAt: first},
		{N: 2, State: comment.StateResolved, UpdatedAt: first.Add(2 * time.Minute)},
		{N: 3, State: comment.StateOpen, Deleted: &comment.Stamp{By: "агент", At: at}, UpdatedAt: first.Add(time.Minute)},
		{N: 4, State: comment.StateOpen, UpdatedAt: first},
	}

	got := comment.HeadOf(threads)

	require.Equal(t, 2, got.Open)
	require.Equal(t, first.Add(2*time.Minute), *got.ChangedAt)
	require.Equal(t, comment.Head{}, comment.HeadOf(nil))
}
