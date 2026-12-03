//go:build integration

package module

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
)

// commentsFile — файл комментариев карты clinic: открытая ветка поля узла карты и решённая ветка узла, которого на карте
// нет.
const commentsFile = `context: 1
map: xpm:map:clinic
comments:
  - id: 5
    ref: xpm:point:clinic/zz
    state: решён
    resolved: {by: Аналитик, at: "2026-11-29T15:00:00+03:00"}
    posts:
      - {by: агент, at: "2026-11-29T14:05:00+03:00", text: "Зачем этот узел?"}
      - {by: Аналитик, at: "2026-11-29T14:55:00+03:00", text: Убрали}
  - id: 2
    ref: xpm:point:clinic/1
    field: name
    state: открыт
    posts:
      - {by: агент, at: "2026-11-29T14:05:00+03:00", text: "Кто звонит пациенту?"}
`

// Ветки файла комментариев ложатся в базу вместе с картой; лист — сначала открытые, отбор по состоянию, счётчики — вся
// карта, ветка узла, которого на карте нет, отмечена.
func TestListMapComments_Database(t *testing.T) {
	t.Parallel()
	db := newEditDB(t, project.MapFile{Name: "docs/xpm/clinic/map.comments.yaml", Data: []byte(commentsFile)})
	ctx := identitytest.Admin(db.analyst)

	got, err := db.uc.ListMapComments(ctx, db.acme.ID, "clinic", exchange.CommentFilter{})

	require.NoError(t, err)
	require.Equal(t, &exchange.MapComments{Open: 1, Resolved: 1, Threads: []exchange.CommentThread{
		{N: 2, Ref: "xpm:point:clinic/1", Field: "name", State: "открыт", Posts: []exchange.CommentPost{
			{By: "агент", At: "2026-11-29T14:05:00+03:00", Text: "Кто звонит пациенту?"},
		}},
		{
			N: 5, Ref: "xpm:point:clinic/zz", State: "решён", Removed: true,
			Resolved: &exchange.CommentStamp{By: "Аналитик", At: "2026-11-29T15:00:00+03:00"},
			Posts: []exchange.CommentPost{
				{By: "агент", At: "2026-11-29T14:05:00+03:00", Text: "Зачем этот узел?"},
				{By: "Аналитик", At: "2026-11-29T14:55:00+03:00", Text: "Убрали"},
			},
		},
	}}, got)
	resolved, err := db.uc.ListMapComments(ctx, db.acme.ID, "clinic", exchange.CommentFilter{State: "решён"})
	require.NoError(t, err)
	require.Len(t, resolved.Threads, 1)
	require.Equal(t, []int{1, 1, 5}, []int{resolved.Open, resolved.Resolved, resolved.Threads[0].N})
}

// Записи комментариев на базе: новая ветка, ответ и решение — с подписью учётной записи и временем часов, повтор ключа
// отдаёт ту же ветку, ветку у элемента, которого нет на карте, не начать; удалённая ветка уходит из листа и файла и
// возвращается с теми же записями. После каждой записи файл комментариев догоняет базу — его пишет кабинет, — журнал
// правок и версия карты не меняются, а сводка веток в карте — меняется.
func TestCommentWrites_Database(t *testing.T) {
	t.Parallel()
	db := newEditDB(t)
	ctx := identitytest.Admin(db.analyst)
	before, err := db.uc.GetMap(ctx, db.acme.ID, "clinic")
	require.NoError(t, err)
	post := exchange.PostCommentInput{
		ProjectID: db.acme.ID, Slug: "clinic", Ref: "xpm:point:clinic/1", Field: "name", Text: "Кто звонит?", Seen: &db.at,
		RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a11",
	}

	posted, err := db.uc.PostComment(ctx, post)
	require.NoError(t, err)
	again, err := db.uc.PostComment(ctx, post)
	require.NoError(t, err)
	replied, err := db.uc.ReplyComment(ctx, exchange.ReplyCommentInput{
		ProjectID: db.acme.ID, Slug: "clinic", N: 1, Text: "Колл-центр", Seen: &db.at, RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a12",
	})
	require.NoError(t, err)
	resolved, err := db.uc.SetCommentState(ctx, exchange.CommentStateInput{ProjectID: db.acme.ID, Slug: "clinic", N: 1, State: "решён", Seen: &db.at})
	require.NoError(t, err)

	require.Equal(t, 1, posted.N)
	require.Equal(t, posted, again, "the key gives back the thread it started")
	require.Equal(t, []exchange.CommentPost{
		{By: "Аналитик", At: "2026-01-01T12:00:00Z", Text: "Кто звонит?"}, {By: "Аналитик", At: "2026-01-01T12:00:00Z", Text: "Колл-центр"},
	}, replied.Posts)
	require.Equal(t, &exchange.CommentStamp{By: "Аналитик", At: "2026-01-01T12:00:00Z"}, resolved.Resolved)
	file := string(db.fork.files["docs/xpm/clinic/map.comments.yaml"])
	require.Contains(t, file, "map: xpm:map:clinic")
	require.Contains(t, file, "state: решён")
	require.Contains(t, file, "text: Колл-центр")
	_, err = db.uc.PostComment(ctx, exchange.PostCommentInput{
		ProjectID: db.acme.ID, Slug: "clinic", Ref: "xpm:point:clinic/zz", Text: "?", Seen: &db.at,
		RequestID: "0193b9a0-1c2d-7e3f-8a4b-5c6d7e8f9a13",
	})
	require.ErrorIs(t, err, exchange.ErrInvalidPost)
	files, err := db.uc.ListMapFiles(ctx, db.acme.ID, "clinic")
	require.NoError(t, err)
	for _, f := range files.Groups[0].Files {
		if f.Name == "map.comments.yaml" {
			require.Equal(t, []string{exchange.WriterApp, exchange.FileWritten}, []string{f.Writer, f.State})
		}
	}
	after, err := db.uc.GetMap(ctx, db.acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, before.Summary.Version, after.Summary.Version, "comments do not touch the journal")
	require.Equal(t, exchange.CommentsHead{}, before.Comments)
	require.Zero(t, after.Comments.Open)
	require.NotNil(t, after.Comments.ChangedAt)

	ref := exchange.CommentRefInput{ProjectID: db.acme.ID, Slug: "clinic", N: 1, Seen: &db.at}
	require.NoError(t, db.uc.DeleteComment(ctx, ref))
	left, err := db.uc.ListMapComments(ctx, db.acme.ID, "clinic", exchange.CommentFilter{})
	require.NoError(t, err)
	require.Empty(t, left.Threads)
	require.NotContains(t, string(db.fork.files["docs/xpm/clinic/map.comments.yaml"]), "Колл-центр")
	require.ErrorIs(t, db.uc.DeleteComment(ctx, ref), exchange.ErrCommentNotFound)
	back, err := db.uc.RestoreComment(ctx, ref)
	require.NoError(t, err)
	require.Equal(t, replied.Posts, back.Posts)
	require.Contains(t, string(db.fork.files["docs/xpm/clinic/map.comments.yaml"]), "Колл-центр")
	_, err = db.uc.RestoreComment(ctx, exchange.CommentRefInput{ProjectID: db.acme.ID, Slug: "clinic", N: 9, Seen: &db.at})
	require.ErrorIs(t, err, exchange.ErrRestoreUnavailable)
}
