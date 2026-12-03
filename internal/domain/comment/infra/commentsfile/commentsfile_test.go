package commentsfile_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/comment"
	"git.stit.tech/stit-core-app/backend/internal/domain/comment/infra/commentsfile"
)

const file = `context: 1
map: xpm:map:clinic
comments:
  - id: 1
    ref: xpm:point:clinic/1
    field: name
    state: решён
    resolved: {by: аналитик студии, at: "2026-11-29T15:00:00+03:00"}
    posts:
      - {by: агент, at: "2026-11-29T14:05:00+03:00", text: "Кто звонит пациенту?"}
      - {by: аналитик студии, at: "2026-11-29T14:50:00+03:00", text: Колл-центр}
  - id: 3
    ref: xpm:map:clinic
    state: открыт
    posts:
      - {by: агент, at: "2026-11-29T16:00:00+03:00", text: "Где этапы?"}
`

// Файл комментариев — ветки по порядку файла: номер, адрес, поле, состояние, кто решил и записи как есть.
func TestParse(t *testing.T) {
	t.Parallel()

	doc, err := commentsfile.New().Parse([]byte(file))

	require.NoError(t, err)
	require.Equal(t, comment.Document{MapRef: "xpm:map:clinic", Threads: []comment.Record{
		{
			N: 1, Ref: "xpm:point:clinic/1", Field: "name", State: "решён",
			Resolved: &comment.Stamp{By: "аналитик студии", At: "2026-11-29T15:00:00+03:00"},
			Posts: []comment.Post{
				{By: "агент", At: "2026-11-29T14:05:00+03:00", Text: "Кто звонит пациенту?"},
				{By: "аналитик студии", At: "2026-11-29T14:50:00+03:00", Text: "Колл-центр"},
			},
		},
		{N: 3, Ref: "xpm:map:clinic", State: "открыт", Posts: []comment.Post{
			{By: "агент", At: "2026-11-29T16:00:00+03:00", Text: "Где этапы?"},
		}},
	}}, doc)

	empty, err := commentsfile.New().Parse([]byte("context: 1\nmap: xpm:map:clinic\ncomments: []\n"))
	require.NoError(t, err)
	require.Equal(t, comment.Document{MapRef: "xpm:map:clinic", Threads: []comment.Record{}}, empty)
}

// Не по схеме общего контекста — ErrInvalidThread; другой номер формата — ErrFormatVersionMismatch.
func TestParse_Refused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		data string
		want error
	}{
		{"not YAML", "comments: [\n", comment.ErrInvalidThread},
		{"extra key", "context: 1\nmap: xpm:map:clinic\ncomments:\n  - {id: 1, ref: xpm:map:clinic, state: открыт, posts: [], note: x}\n", comment.ErrInvalidThread},
		{"another list", "context: 1\nmap: xpm:map:clinic\nmarks: []\n", comment.ErrInvalidThread},
		{"no context", "map: xpm:map:clinic\ncomments: []\n", comment.ErrInvalidThread},
		{"no map", "context: 1\ncomments: []\n", comment.ErrInvalidThread},
		{"no comments", "context: 1\nmap: xpm:map:clinic\n", comment.ErrInvalidThread},
		{"number as text", "context: 1\nmap: xpm:map:clinic\ncomments:\n  - {id: один, ref: xpm:map:clinic, state: открыт, posts: []}\n", comment.ErrInvalidThread},
		{"two documents", "context: 1\nmap: xpm:map:clinic\ncomments: []\n---\ncontext: 1\n", comment.ErrInvalidThread},
		{"another format", "context: 2\nmap: xpm:map:clinic\ncomments: []\n", comment.ErrFormatVersionMismatch},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := commentsfile.New().Parse([]byte(tc.data))
			require.ErrorIs(t, err, tc.want)
		})
	}
}

// Запись файла: ключи по порядку схемы, время — строкой в кавычках, поля и отметки нет — нет ключа; разбор записанного
// отдаёт тот же файл. Пустой список — тоже файл комментариев.
func TestFormat(t *testing.T) {
	t.Parallel()
	doc := comment.Document{MapRef: "xpm:map:clinic", Threads: []comment.Record{
		{
			N: 1, Ref: "xpm:point:clinic/1", Field: "name", State: "решён",
			Resolved: &comment.Stamp{By: "аналитик студии", At: "2026-11-29T15:00:00+03:00"},
			Posts:    []comment.Post{{By: "агент", At: "2026-11-29T14:05:00+03:00", Text: "Кто звонит пациенту?"}},
		},
		{N: 3, Ref: "xpm:map:clinic", State: "открыт", Posts: []comment.Post{{By: "агент", At: "2026-11-29T16:00:00Z", Text: "Где этапы?"}}},
	}}

	got, err := commentsfile.New().Format(doc)

	require.NoError(t, err)
	require.Equal(t, `context: 1
map: xpm:map:clinic
comments:
  - id: 1
    ref: xpm:point:clinic/1
    field: name
    state: решён
    resolved:
      by: аналитик студии
      at: "2026-11-29T15:00:00+03:00"
    posts:
      - by: агент
        at: "2026-11-29T14:05:00+03:00"
        text: Кто звонит пациенту?
  - id: 3
    ref: xpm:map:clinic
    state: открыт
    posts:
      - by: агент
        at: "2026-11-29T16:00:00Z"
        text: Где этапы?
`, string(got))
	back, err := commentsfile.New().Parse(got)
	require.NoError(t, err)
	require.Equal(t, doc, back)
	empty, err := commentsfile.New().Format(comment.Document{MapRef: "xpm:map:clinic", Threads: []comment.Record{}})
	require.NoError(t, err)
	parsed, err := commentsfile.New().Parse(empty)
	require.NoError(t, err)
	require.Empty(t, parsed.Threads)
}

// Текст, который писатель не пишет (не UTF-8), — ошибка записи, а не файл.
func TestFormat_Refused(t *testing.T) {
	t.Parallel()
	_, err := commentsfile.New().Format(comment.Document{MapRef: "xpm:map:clinic", Threads: []comment.Record{
		{N: 1, Ref: "xpm:map:clinic", State: "открыт", Posts: []comment.Post{{By: "агент", At: "2026-11-29T16:00:00Z", Text: "\xff"}}},
	}})
	require.Error(t, err)
}
