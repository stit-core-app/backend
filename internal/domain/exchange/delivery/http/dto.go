package http

import (
	"encoding/json"
	"time"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
)

type ExchangeLoadInput struct {
	ID string `doc:"ID проекта" maxLength:"64" path:"id"`
}

type ExchangeLoadOutput struct {
	Body struct {
		Data ExchangeReportView `json:"data"`
	}
}

type ExchangeReportView struct {
	Maps []ExchangeMapLoadView `json:"maps"`
}

type ExchangeMapLoadView struct {
	Map      string                `json:"map"`
	Outcome  string                `json:"outcome"  enum:"loaded,in-base"`
	Findings []ExchangeFindingView `json:"findings"`
}

type ExchangeFindingView struct {
	Code     string `json:"code"`
	Severity string `json:"severity" enum:"error,warning,info"`
	Message  string `json:"message"`
	File     string `json:"file"`
}

func (v *ExchangeReportView) FromReport(r *exchange.LoadReport) {
	v.Maps = make([]ExchangeMapLoadView, len(r.Maps))
	for i, m := range r.Maps {
		v.Maps[i] = ExchangeMapLoadView{Map: m.Slug, Outcome: m.Outcome, Findings: make([]ExchangeFindingView, len(m.Findings))}
		for j, f := range m.Findings {
			v.Maps[i].Findings[j] = ExchangeFindingView{Code: f.Code, Severity: f.Severity, Message: f.Message, File: f.File}
		}
	}
}

type ExchangeMapsInput struct {
	ID string `doc:"ID проекта" maxLength:"64" path:"id"`
	paging.Page
}

type ExchangeMapsOutput struct {
	Body struct {
		Data  []ExchangeMapCardView `json:"data"`
		Total int                   `json:"total"`
		Page  int                   `json:"page"`
		Size  int                   `json:"size"`
	}
}

type ExchangeMapInput struct {
	ID  string `doc:"ID проекта"                        maxLength:"64"  path:"id"`
	Map string `doc:"Папка карты в docs/xpm"            maxLength:"100" path:"map" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
}

type ExchangeMapOutput struct {
	Body struct {
		Data ExchangeMapView `json:"data"`
	}
}

type ExchangeStampView struct {
	By string    `json:"by"`
	At time.Time `json:"at"`
}

type ExchangeFolderView struct {
	Access         string             `json:"access"                     enum:"editable,read-only"`
	ReadOnlyReason string             `json:"read_only_reason,omitempty"`
	Sync           string             `json:"sync"                       enum:"ok,behind,changed,missing"`
	Loaded         *ExchangeStampView `json:"loaded,omitempty"`
	WrittenAt      *time.Time         `json:"written_at,omitempty"       doc:"Когда файлы карты последний раз записаны из базы; не записывались — поля нет"`
}

type ExchangeMapSummaryView struct {
	Map     string             `json:"map"`
	Ref     string             `json:"ref"`
	Name    string             `json:"name"`
	Status  string             `json:"status"  enum:"draft,stable"`
	Version int                `json:"version"`
	Folder  ExchangeFolderView `json:"folder"`
	Default bool               `json:"default" doc:"Карта по умолчанию «Как работать со stit-core» встроенного проекта: первой в перечне карт каждого проекта"`
}

type ExchangeMapLinkView struct {
	Project string `json:"project" doc:"ID проекта, где живёт карта: её читают и правят по его адресу"                                               format:"uuid"`
	Org     string `json:"org"     doc:"Организация этого проекта"`
}

type ExchangeEditView struct {
	At string `json:"at" doc:"Время правки строкой, как в файле правок"`
	By string `json:"by"`
}

type ExchangeMapCardView struct {
	ExchangeMapSummaryView
	Modality     string               `json:"modality"              doc:"Модальность из паспорта карты: как есть, как будет или гибрид"                                                                                                              enum:"как есть,как будет,гибрид"`
	LastChange   *ExchangeEditView    `json:"last_change,omitempty" doc:"Последняя правка карты; правок нет — поля нет"`
	PendingCount int                  `json:"pending_count"         doc:"Сколько правок карты ждут разбора"`
	Link         *ExchangeMapLinkView `json:"link,omitempty"        doc:"Карта — ссылка на карту другого проекта, а не своя: открывать по link.project; своя карта — поля нет"`
}

type ExchangeOrderView struct {
	Stages    []string `json:"stages"`
	Channels  []string `json:"channels"`
	Nodes     []string `json:"nodes"`
	Zones     []string `json:"zones"`
	Corridors []string `json:"corridors"`
}

type ExchangeChangeView struct {
	N      int      `json:"n"`
	At     string   `json:"at"`
	By     string   `json:"by"`
	Action string   `json:"action"`
	State  string   `json:"state"  enum:"допущение,столкновение"`
	Refs   []string `json:"refs"`
}

type ExchangeMapView struct {
	ExchangeMapSummaryView
	Source  string               `json:"source"  doc:"Файл map.yaml как есть"`
	Content map[string]any       `json:"content" doc:"Карта по схеме слоя map.schema.json: файл map.yaml в JSON"`
	Order   ExchangeOrderView    `json:"order"`
	Pending []ExchangeChangeView `json:"pending"`
	Locked  []string             `json:"locked"`
}

type ExchangeEditMapInput struct {
	ID   string `doc:"ID проекта"                        maxLength:"64"  path:"id"`
	Map  string `doc:"Папка карты в docs/xpm"            maxLength:"100" path:"map" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
	Body struct {
		Action          string               `json:"action"           doc:"Действие над элементом — slug словаря действий"                                                                                                                                                                                  enum:"add,edit,remove,connect,move,undo"`
		Target          ExchangeChangeTarget `json:"target"`
		Value           json.RawMessage      `json:"value,omitempty"  doc:"Значение действия по схеме слоя: элемент без id, значение поля, линия, место узла, сосед дорожки или номер отменяемой правки"`
		ExpectedVersion int                  `json:"expected_version" doc:"Версия журнала карты, которую видел кабинет: version из getMap или из ответа прошлой правки"                                                                                                                                     minimum:"0"`
		SeenLoad        *time.Time           `json:"seen_load"        doc:"Отметка загрузки, с которой открыт вид: folder.loaded.at из getMap, null — карту не загружали; сверяется до миллисекунды"`
		RequestID       string               `json:"request_id"       doc:"Ключ запроса — новый UUID на правку: повтор с ним отдаёт записанную правку"                                                                                                                                                      format:"uuid"`
	}
}

type ExchangeChangeTarget struct {
	Ref   string `json:"ref"             doc:"Адрес элемента xpm:<вид>:<карта>/<id>; новый элемент — без id, карта целиком — xpm:map:<карта>"                                                          maxLength:"200" minLength:"1"`
	Field string `json:"field,omitempty" doc:"Поле первого уровня элемента; без поля — элемент целиком"                                                                                                maxLength:"64"`
}

type ExchangeEditMapOutput struct {
	Body struct {
		Data ExchangeChangeResultView `json:"data"`
	}
}

type ExchangeChangeResultView struct {
	N       int                      `json:"n"       doc:"Номер правки в журнале карты"`
	Version int                      `json:"version" doc:"Версия журнала сразу после правки — expected_version следующей; у повтора ключа — тоже после неё"`
	State   *string                  `json:"state"   doc:"Статус правки: у правки человека — null"`
	Items   []ExchangeChangeItemView `json:"items"   doc:"Элементы правки по порядку: адрес, поле, вид и значения до и после"`
}

type ExchangeChangeItemView struct {
	Ref    string          `json:"ref"`
	Field  string          `json:"field,omitempty"`
	Op     string          `json:"op"               enum:"добавление,изменение,удаление,перестановка"`
	Before json.RawMessage `json:"before,omitempty" doc:"Значение до: нет — у добавления; у перестановки — сосед слева, null — первая"`
	After  json.RawMessage `json:"after,omitempty"  doc:"Значение после: нет — у удаления; у перестановки — сосед слева, null — первая"`
}

func (v *ExchangeChangeResultView) FromOutput(o *exchange.EditMapOutput) {
	v.N, v.Version = o.N, o.Version
	if o.State != "" {
		v.State = &o.State
	}
	v.Items = make([]ExchangeChangeItemView, len(o.Items))
	for i, it := range o.Items {
		v.Items[i] = ExchangeChangeItemView{Ref: it.Ref, Field: it.Field, Op: it.Op, Before: it.Before, After: it.After}
	}
}

func (v *ExchangeMapSummaryView) FromSummary(s exchange.MapSummary) {
	v.Map, v.Ref, v.Name, v.Status, v.Version, v.Default = s.Slug, "xpm:map:"+s.Slug, s.Name, s.Status, s.Version, s.Default
	v.Folder = ExchangeFolderView{Access: s.Folder.Access, ReadOnlyReason: s.Folder.ReadOnlyReason, Sync: s.Folder.Sync}
	if s.Folder.Loaded != nil {
		v.Folder.Loaded = &ExchangeStampView{By: s.Folder.Loaded.By, At: s.Folder.Loaded.At}
	}
	v.Folder.WrittenAt = s.Folder.WrittenAt
}

func (v *ExchangeMapCardView) FromCard(c exchange.MapCard) {
	v.FromSummary(c.Summary)
	v.Modality = c.Modality
	v.PendingCount = c.Pending
	if c.Last != nil {
		v.LastChange = &ExchangeEditView{At: c.Last.At, By: c.Last.By}
	}
	if c.Link != nil {
		v.Link = &ExchangeMapLinkView{Project: c.Link.ProjectID, Org: c.Link.Org}
	}
}

func (v *ExchangeMapView) FromView(m *exchange.MapView) {
	v.FromSummary(m.Summary)
	v.Source = string(m.Source)
	v.Content = m.Tree
	v.Order = ExchangeOrderView{
		Stages: m.Order.Stages, Channels: m.Order.Channels, Nodes: m.Order.Nodes, Zones: m.Order.Zones, Corridors: m.Order.Corridors,
	}
	v.Pending = make([]ExchangeChangeView, len(m.Pending))
	for i, c := range m.Pending {
		v.Pending[i] = ExchangeChangeView{N: c.N, At: c.At, By: c.By, Action: c.Action, State: c.State, Refs: c.Refs}
	}
	v.Locked = m.Locked
}

type ExchangeOverwriteMapInput struct {
	ID   string `doc:"ID проекта"                        maxLength:"64"  path:"id"`
	Map  string `doc:"Папка карты в docs/xpm"            maxLength:"100" path:"map" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
	Body struct {
		Mode      string                    `json:"mode"                 doc:"preview — показ, confirm — запись после «да» человека"                                              enum:"preview,confirm"`
		SeenFiles []ExchangeFingerprintView `json:"seen_files,omitempty" doc:"Файлы показа — files из ответа preview: name и sha256; нужны у confirm"                             maxItems:"32"`
	}
}

type ExchangeFingerprintView struct {
	Name   string `json:"name"   doc:"Файл от корня форка"                                                             maxLength:"300"`
	SHA256 string `json:"sha256" doc:"sha256 содержимого на диске; файла нет — пусто"                                  maxLength:"64"`
}

type ExchangeOverwriteFileView struct {
	Name   string `json:"name"   doc:"Файл от корня форка"`
	SHA256 string `json:"sha256" doc:"sha256 содержимого на диске; файла нет — пусто"`
	State  string `json:"state"  doc:"Что станет с файлом: replace — заменится, create — появится, same — уже такой, keep — остаётся как есть"                                                                 enum:"replace,create,same,keep"`
}

type ExchangeOverwriteView struct {
	Replaced []string                    `json:"replaced" doc:"Файлы, чьё содержимое заменится картой базы и пропадёт"`
	Files    []ExchangeOverwriteFileView `json:"files"    doc:"Файлы папки карты по порядку: отпечаток диска и что с файлом станет"`
	Written  bool                        `json:"written"  doc:"Файлы заменены: ответ на confirm"`
}

func (v *ExchangeOverwriteView) FromReport(r *exchange.OverwriteReport) {
	v.Replaced, v.Written = r.Replaced, r.Written
	v.Files = make([]ExchangeOverwriteFileView, len(r.Files))
	for i, f := range r.Files {
		v.Files[i] = ExchangeOverwriteFileView{Name: f.Name, SHA256: f.SHA256, State: f.State}
	}
}

type ExchangeOverwriteMapOutput struct {
	Body struct {
		Data ExchangeOverwriteView `json:"data"`
	}
}
