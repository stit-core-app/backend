package comment_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/comment"
)

// Ветку из файла LoadThread пускает только с подписями и текстами, в которых есть не пробел и нет NUL, и с записями по
// времени.
func FuzzLoadThread(f *testing.F) {
	f.Add("агент", "Кто звонит?", "2026-11-29T14:05:00+03:00", "аналитик", "Колл-центр", "2026-11-29T15:00:00Z")
	f.Add(" ", "a\x00b", "2026-02-30T15:00:00Z", "", "\t", "2026-11-29T14:05:00")
	f.Fuzz(func(t *testing.T, by1, text1, at1, by2, text2, at2 string) {
		r := comment.Record{N: 1, Ref: "xpm:point:clinic/1", State: comment.StateOpen, Posts: []comment.Post{
			{By: by1, At: at1, Text: text1}, {By: by2, At: at2, Text: text2},
		}}
		got, err := comment.LoadThread("p1", "clinic", r)
		if err != nil {
			require.ErrorIs(t, err, comment.ErrInvalidThread)
			return
		}
		for _, s := range []string{by1, text1, by2, text2} {
			require.NotEmpty(t, strings.TrimSpace(s))
			require.NotContains(t, s, "\x00")
		}
		first, err := time.Parse(time.RFC3339, got.Posts[0].At)
		require.NoError(t, err)
		second, err := time.Parse(time.RFC3339, got.Posts[1].At)
		require.NoError(t, err)
		require.False(t, second.Before(first))
	})
}
