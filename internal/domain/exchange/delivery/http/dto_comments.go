package http

import (
	"time"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
)

type ExchangeMapCommentsInput struct {
	ID    string `doc:"ID проекта"                                                                                                                                                                                   maxLength:"64"                 path:"id"`
	Map   string `doc:"Папка карты в docs/xpm"                                                                                                                                                                       maxLength:"100"                path:"map"                                 pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
	Ref   string `doc:"Адрес элемента xpm:<вид>:<карта>/<id>, карты xpm:map:<карта> или подготовки xpm:prep:<карта>: ветки ровно этого адреса"                                                                       maxLength:"200"                pattern:"^[a-z]+:[a-z][a-z0-9-]*(:\\S+)?$" query:"ref"`
	State string `doc:"открыт или решён; нет — ветки в обоих состояниях"                                                                                                                                             enum:"открыт,решён"            query:"state"`
}

type ExchangeCommentsHeadView struct {
	Open      int        `json:"open"       doc:"Открытые ветки карты без удалённых"`
	ChangedAt *time.Time `json:"changed_at" doc:"Время последней перемены любой ветки: запись, ответ, состояние, удаление, возврат, загрузка из файлов; веток нет — null"                                                                                              nullable:"true"`
}

type ExchangeCommentCountsView struct {
	Open     int `json:"open"     doc:"Открытые ветки карты"`
	Resolved int `json:"resolved" doc:"Решённые ветки карты"`
}

type ExchangeCommentPostView struct {
	By   string `json:"by"   doc:"Подпись из настроек кабинета или «агент»"`
	At   string `json:"at"   doc:"Время записи строкой RFC 3339, как в файле комментариев"`
	Text string `json:"text"`
}

type ExchangeCommentStampView struct {
	By string `json:"by"`
	At string `json:"at"`
}

type ExchangeCommentThreadView struct {
	ID             int                       `json:"id"                 doc:"Номер ветки в карте"`
	Ref            string                    `json:"ref"                doc:"Адрес элемента, карты целиком или подготовки"`
	Field          string                    `json:"field,omitempty"    doc:"Поле первого уровня элемента; нет — ветка обо всём элементе"`
	State          string                    `json:"state"              enum:"открыт,решён"`
	Resolved       *ExchangeCommentStampView `json:"resolved,omitempty" doc:"Кто и когда решил — только у решённой"`
	Posts          []ExchangeCommentPostView `json:"posts"              doc:"Записи по порядку: первая — вопрос, сомнение или поправка, дальше ответы"`
	Replies        int                       `json:"replies"            doc:"Число ответов: записи после первой"`
	ElementRemoved bool                      `json:"element_removed"    doc:"Элемента на карте нет; ветка остаётся, пока её не решат"`
}

type ExchangeMapCommentsView struct {
	Map     string                      `json:"map"`
	Counts  ExchangeCommentCountsView   `json:"counts"  doc:"Ветки всей карты без учёта отбора"`
	Threads []ExchangeCommentThreadView `json:"threads" doc:"Ветки под отбором: сначала открытые, потом решённые, внутри — по номеру"`
}

func (v *ExchangeMapCommentsView) FromComments(slug string, c *exchange.MapComments) {
	*v = ExchangeMapCommentsView{
		Map: slug, Counts: ExchangeCommentCountsView{Open: c.Open, Resolved: c.Resolved},
		Threads: make([]ExchangeCommentThreadView, len(c.Threads)),
	}
	for i := range c.Threads {
		v.Threads[i].FromThread(&c.Threads[i])
	}
}

func (v *ExchangeCommentThreadView) FromThread(t *exchange.CommentThread) {
	*v = ExchangeCommentThreadView{
		ID: t.N, Ref: t.Ref, Field: t.Field, State: t.State, Posts: make([]ExchangeCommentPostView, len(t.Posts)),
		Replies: len(t.Posts) - 1, ElementRemoved: t.Removed,
	}
	for j, p := range t.Posts {
		v.Posts[j] = ExchangeCommentPostView(p)
	}
	if t.Resolved != nil {
		v.Resolved = &ExchangeCommentStampView{By: t.Resolved.By, At: t.Resolved.At}
	}
}

type ExchangePostCommentInput struct {
	ID   string `doc:"ID проекта"                        maxLength:"64"  path:"id"`
	Map  string `doc:"Папка карты в docs/xpm"            maxLength:"100" path:"map" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
	Body struct {
		Ref       string     `json:"ref"             doc:"Адрес элемента xpm:<вид>:<карта>/<id>, карты xpm:map:<карта> или подготовки xpm:prep:<карта>; у линии и барьера — их точка"                                                                         maxLength:"200"   minLength:"1"`
		Field     string     `json:"field,omitempty" doc:"Поле первого уровня элемента по схеме слоя; нет — ветка обо всём элементе"                                                                                                                          maxLength:"64"`
		Text      string     `json:"text"            doc:"Первая запись ветки: вопрос, сомнение или поправка"                                                                                                                                                 maxLength:"10000" minLength:"1"`
		SeenLoad  *time.Time `json:"seen_load"       doc:"Отметка загрузки, с которой открыт вид: folder.loaded.at из getMap, null — карту не загружали"`
		RequestID string     `json:"request_id"      doc:"Ключ запроса — новый UUID на запись: повтор с ним отдаёт ту же ветку"                                                                                                                               format:"uuid"`
	}
}

type ExchangeReplyCommentInput struct {
	ID   string `doc:"ID проекта"                          maxLength:"64"  path:"id"`
	Map  string `doc:"Папка карты в docs/xpm"              maxLength:"100" path:"map" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
	N    int    `doc:"Номер ветки в карте"                 minimum:"1"     path:"n"`
	Body struct {
		Text      string     `json:"text"       doc:"Ответ в конец ветки"                                                                                                                               maxLength:"10000" minLength:"1"`
		SeenLoad  *time.Time `json:"seen_load"  doc:"Отметка загрузки, с которой открыт вид: folder.loaded.at из getMap, null — карту не загружали"`
		RequestID string     `json:"request_id" doc:"Ключ запроса — новый UUID на запись: повтор с ним отдаёт ту же ветку"                                                                              format:"uuid"`
	}
}

type ExchangeCommentStateInput struct {
	ID   string `doc:"ID проекта"                          maxLength:"64"  path:"id"`
	Map  string `doc:"Папка карты в docs/xpm"              maxLength:"100" path:"map" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
	N    int    `doc:"Номер ветки в карте"                 minimum:"1"     path:"n"`
	Body struct {
		State    string     `json:"state"     doc:"решён — ветку решили, открыт — открыли снова"                                                                                                      enum:"открыт,решён"`
		SeenLoad *time.Time `json:"seen_load" doc:"Отметка загрузки, с которой открыт вид: folder.loaded.at из getMap, null — карту не загружали"`
	}
}

type ExchangeCommentThreadOutput struct {
	Body struct {
		Data ExchangeCommentThreadView `json:"data"`
	}
}

type ExchangeMapCommentsOutput struct {
	Body struct {
		Data ExchangeMapCommentsView `json:"data"`
	}
}

type ExchangeDeleteCommentInput struct {
	ID       string    `doc:"ID проекта"                                                                                                                                          maxLength:"64"    path:"id"`
	Map      string    `doc:"Папка карты в docs/xpm"                                                                                                                              maxLength:"100"   path:"map" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
	N        int       `doc:"Номер ветки в карте"                                                                                                                                 minimum:"1"       path:"n"`
	SeenLoad time.Time `doc:"Отметка загрузки, с которой открыт вид: folder.loaded.at из getMap; нет — карту не загружали"                                                        query:"seen_load"`
}

type ExchangeRestoreCommentInput struct {
	ID   string `doc:"ID проекта"                          maxLength:"64"  path:"id"`
	Map  string `doc:"Папка карты в docs/xpm"              maxLength:"100" path:"map" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
	N    int    `doc:"Номер ветки в карте"                 minimum:"1"     path:"n"`
	Body struct {
		SeenLoad *time.Time `json:"seen_load" doc:"Отметка загрузки, с которой открыт вид: folder.loaded.at из getMap, null — карту не загружали"`
	}
}
