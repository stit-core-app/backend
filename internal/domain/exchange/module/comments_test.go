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
