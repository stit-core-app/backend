package comment_test

import (
	"testing"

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
