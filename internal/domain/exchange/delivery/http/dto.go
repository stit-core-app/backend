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
			v.Maps[i].Findings[j] = findingView(f)
		}
	}
}

// findingView — находка утилиты слоя в ответе.
func findingView(f exchange.Finding) ExchangeFindingView {
	return ExchangeFindingView{Code: f.Code, Severity: f.Severity, Message: f.Message, File: f.File}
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
	FilesWrite     string             `json:"files_write"                doc:"Пишет ли приложение файлы карты на этом устройстве: open — да; closed — папка закрыта для записи, правки ждут в базе; unavailable — форка нет, правка отказывает 503"                                                                                                                enum:"open,closed,unavailable"`
}

type ExchangeMapSummaryView struct {
	Map     string             `json:"map"`
	Ref     string             `json:"ref"`
	Name    string             `json:"name"`
	Status  string             `json:"status"  enum:"draft,stable"`
	Version int                `json:"version"`
	Folder  ExchangeFolderView `json:"folder"`
	Default bool               `json:"default" doc:"Карта по умолчанию «Как работать со stit-core» встроенного проекта stit-core: её кабинет открывает, когда не знает, какую"`
}

type ExchangeEditView struct {
	At string `json:"at" doc:"Время правки строкой, как в файле правок"`
	By string `json:"by"`
}

type ExchangeMapCardView struct {
	ExchangeMapSummaryView
	Modality     string            `json:"modality"              doc:"Модальность из паспорта карты: как есть, как будет или гибрид"                                                   enum:"как есть,как будет,гибрид"`
	Purpose      string            `json:"purpose,omitempty"     doc:"Цель картирования из паспорта (map.purpose); нет цели — поля нет"`
	LastChange   *ExchangeEditView `json:"last_change,omitempty" doc:"Последняя правка карты; правок нет — поля нет"`
	PendingCount int               `json:"pending_count"         doc:"Сколько правок карты ждут разбора"`
}

type ExchangeOrderView struct {
	Stages    []string `json:"stages"`
	Channels  []string `json:"channels"`
	Nodes     []string `json:"nodes"`
	Zones     []string `json:"zones"`
	Corridors []string `json:"corridors"`
}

type ExchangeChangeView struct {
	N      int                      `json:"n"`
	At     string                   `json:"at"`
	By     string                   `json:"by"`
	Action string                   `json:"action"`
	State  string                   `json:"state"  enum:"допущение,столкновение"`
	Refs   []string                 `json:"refs"`
	Items  []ExchangeChangeItemView `json:"items"  doc:"Элементы правки по порядку с местами на карте: у столкновения before — что видел автор, after — пришедшее, current — действующее"`
}

type ExchangeMapView struct {
	ExchangeMapSummaryView
	Source   string                   `json:"source"   doc:"Файл map.yaml как есть"`
	Content  map[string]any           `json:"content"  doc:"Карта по схеме слоя map.schema.json: файл map.yaml в JSON"`
	Order    ExchangeOrderView        `json:"order"`
	Pending  []ExchangeChangeView     `json:"pending"`
	Locked   []string                 `json:"locked"`
	Comments ExchangeCommentsHeadView `json:"comments" doc:"Сводка веток комментариев для опроса: изменился changed_at — кабинет перечитывает listMapComments"`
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
	State   *string                  `json:"state"   doc:"Статус правки: у правки человека — null; столкновение — правка на карту не встала, кабинет показывает выбор"                                                                                       enum:"столкновение"`
	Items   []ExchangeChangeItemView `json:"items"   doc:"Элементы правки по порядку: адрес, поле, вид, значения до и после и место на карте сейчас"`
}

type ExchangeChangeItemView struct {
	Ref     string                   `json:"ref"`
	Field   string                   `json:"field,omitempty"`
	Op      string                   `json:"op"                enum:"добавление,изменение,удаление,перестановка"`
	Before  json.RawMessage          `json:"before,omitempty"  doc:"Значение до: нет — у добавления; у перестановки — сосед слева, null — первая"`
	After   json.RawMessage          `json:"after,omitempty"   doc:"Значение после: нет — у удаления; у перестановки — сосед слева, null — первая"`
	Current json.RawMessage          `json:"current,omitempty" doc:"Значение места на карте сейчас; нет — места на карте нет. Только в ответе правки, разбора и в pending"`
	Change  *ExchangeChangeStampView `json:"change,omitempty"  doc:"Действующая правка места — последняя, что его меняла, у переноса — его автор и время; нет — не меняла ни одна. Только в ответе правки, разбора и в pending"`
}

type ExchangeChangeStampView struct {
	N  int    `json:"n"`
	By string `json:"by"`
	At string `json:"at"`
}

func (v *ExchangeChangeResultView) FromOutput(o *exchange.EditMapOutput) {
	v.N, v.Version = o.N, o.Version
	if o.State != "" {
		v.State = &o.State
	}
	v.Items = placedViews(o.Items)
}

// placedViews — элементы правки с местами на карте в виде провода.
func placedViews(items []exchange.PlacedItem) []ExchangeChangeItemView {
	out := make([]ExchangeChangeItemView, len(items))
	for i, it := range items {
		out[i] = ExchangeChangeItemView{Ref: it.Ref, Field: it.Field, Op: it.Op, Before: it.Before, After: it.After, Current: it.Current}
		if it.Behind != nil {
			out[i].Change = &ExchangeChangeStampView{N: it.Behind.N, By: it.Behind.By, At: it.Behind.At}
		}
	}
	return out
}

func (v *ExchangeMapSummaryView) FromSummary(s exchange.MapSummary) {
	v.Map, v.Ref, v.Name, v.Status, v.Version, v.Default = s.Slug, "xpm:map:"+s.Slug, s.Name, s.Status, s.Version, s.Default
	v.Folder = ExchangeFolderView{Access: s.Folder.Access, ReadOnlyReason: s.Folder.ReadOnlyReason, Sync: s.Folder.Sync}
	v.Folder.FilesWrite = s.Folder.FilesWrite
	if s.Folder.Loaded != nil {
		v.Folder.Loaded = &ExchangeStampView{By: s.Folder.Loaded.By, At: s.Folder.Loaded.At}
	}
	v.Folder.WrittenAt = s.Folder.WrittenAt
}

func (v *ExchangeMapCardView) FromCard(c exchange.MapCard) {
	v.FromSummary(c.Summary)
	v.Modality = c.Modality
	v.Purpose = c.Purpose
	v.PendingCount = c.Pending
	if c.Last != nil {
		v.LastChange = &ExchangeEditView{At: c.Last.At, By: c.Last.By}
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
		v.Pending[i] = ExchangeChangeView{N: c.N, At: c.At, By: c.By, Action: c.Action, State: c.State, Refs: c.Refs, Items: placedViews(c.Items)}
	}
	v.Locked = m.Locked
	v.Comments = ExchangeCommentsHeadView{Open: m.Comments.Open, ChangedAt: m.Comments.ChangedAt}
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

type ExchangeMapFileInput struct {
	ID   string `doc:"ID проекта"                                       maxLength:"64"  path:"id"`
	Map  string `doc:"Папка карты в docs/xpm"                           maxLength:"100" path:"map"  pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
	Name string `doc:"Имя файла из дерева listMapFiles"                 maxLength:"40"  path:"name" pattern:"^[a-z][a-z.]*$"`
}

type ExchangeFileView struct {
	Name       string     `json:"name"`
	Path       string     `json:"path"        doc:"Путь от корня форка"`
	Role       string     `json:"role"        enum:"map,map-text,comments,changes,marks,findings,prep,transcripts"`
	Writer     string     `json:"writer"      doc:"Кто пишет файл"                                                                                                   enum:"app,app-build,agent,findings"`
	Exists     bool       `json:"exists"`
	Size       *int64     `json:"size"        doc:"Размер в байтах; файла нет или он не прочитан — null"                                                             nullable:"true"`
	ModifiedAt *time.Time `json:"modified_at" doc:"Когда файл изменён на диске; файла нет или он не прочитан — null"                                                 nullable:"true"`
	State      string     `json:"state"       doc:"Состояние записи"                                                                                                 enum:"written,behind,changed,missing,outside,unchecked,unreadable"`
}

func (v *ExchangeFileView) FromInfo(f exchange.MapFileInfo) {
	*v = ExchangeFileView{
		Name: f.Name, Path: f.Path, Role: f.Role, Writer: f.Writer, Exists: f.Exists, Size: f.Size, ModifiedAt: f.Modified,
		State: f.State,
	}
}

type ExchangeFileGroupView struct {
	ID    string             `json:"id"    doc:"Папка дерева: map — файлы слоя карты, prep — подготовка встреч"                                              enum:"map,prep"`
	Files []ExchangeFileView `json:"files"`
}

type ExchangeMapFilesView struct {
	Map        string                  `json:"map"`
	Name       string                  `json:"name"`
	Root       string                  `json:"root,omitempty"       doc:"Абсолютный путь корня форка, как его подключили: полный путь файла — root и path. У встроенного проекта поля нет: его папка — в данных приложения"`
	Sync       string                  `json:"sync"                 doc:"Файлы карты против базы по сверке с диском"                                                                                                                                                                                                                       enum:"ok,behind,changed,missing"`
	Loaded     *ExchangeStampView      `json:"loaded,omitempty"`
	WrittenAt  *time.Time              `json:"written_at,omitempty" doc:"Когда файлы карты последний раз записаны из базы; не записывались — поля нет"`
	FilesWrite string                  `json:"files_write"          doc:"Пишет ли приложение файлы карты на этом устройстве, как у getMap"                                                                                                                                                                                                 enum:"open,closed,unavailable"`
	Groups     []ExchangeFileGroupView `json:"groups"`
}

func (v *ExchangeMapFilesView) FromView(m *exchange.MapFilesView) {
	*v = ExchangeMapFilesView{Map: m.Slug, Name: m.Name, Root: m.Root, Sync: m.Folder.Sync, WrittenAt: m.Folder.WrittenAt}
	v.FilesWrite = m.Folder.FilesWrite
	if m.Folder.Loaded != nil {
		v.Loaded = &ExchangeStampView{By: m.Folder.Loaded.By, At: m.Folder.Loaded.At}
	}
	v.Groups = make([]ExchangeFileGroupView, len(m.Groups))
	for i, g := range m.Groups {
		v.Groups[i] = ExchangeFileGroupView{ID: g.ID, Files: make([]ExchangeFileView, len(g.Files))}
		for j, f := range g.Files {
			v.Groups[i].Files[j].FromInfo(f)
		}
	}
}

type ExchangeMapFilesOutput struct {
	Body struct {
		Data ExchangeMapFilesView `json:"data"`
	}
}

type ExchangeFileContentView struct {
	ExchangeFileView
	SHA256 string `json:"sha256" doc:"sha256 содержимого"`
	Text   string `json:"text"   doc:"Содержимое текстом UTF-8"`
}

func (v *ExchangeFileContentView) FromContent(c *exchange.MapFileContent) {
	v.FromInfo(c.MapFileInfo)
	v.SHA256, v.Text = c.SHA256, c.Text
}

type ExchangeMapFileOutput struct {
	Body struct {
		Data ExchangeFileContentView `json:"data"`
	}
}

type ExchangeMapChangesInput struct {
	ID    string   `doc:"ID проекта"                                                                                                                                                     maxLength:"64"                                                                                 path:"id"`
	Map   string   `doc:"Папка карты в docs/xpm"                                                                                                                                         maxLength:"100"                                                                                path:"map"                                 pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
	State []string `doc:"Статусы через запятую; нет — все правки, и без статуса"                                                                                                         enum:"допущение,столкновение,подтверждено,отклонено"                                           maxItems:"4"                               query:"state"`
	Ref   string   `doc:"Адрес элемента xpm:<вид>:<карта>/<id> или карты xpm:map:<карта>: правки с элементом ровно по нему"                                                              maxLength:"200"                                                                                pattern:"^[a-z]+:[a-z][a-z0-9-]*(:\\S+)?$" query:"ref"`
	Order string   `default:"asc"                                                                                                                                                        doc:"asc — с давних, desc — с последних"                                                       enum:"asc,desc"                            query:"order"`
	paging.Page
}

type ExchangeChangeCountsView struct {
	Pending    int `json:"pending"    doc:"Неразобранные: допущения и столкновения"`
	Assumed    int `json:"assumed"`
	Collisions int `json:"collisions"`
	Confirmed  int `json:"confirmed"`
	Rejected   int `json:"rejected"`
	Matched    int `json:"matched"    doc:"Правки под state и ref без учёта страницы; без отбора — все правки журнала"`
}

type ExchangeDecisionView struct {
	N    int    `json:"n"    doc:"Номер правки confirm или reject, которой правку разобрали"`
	By   string `json:"by"`
	At   string `json:"at"   doc:"Время разбора строкой, как в файле правок"`
	From string `json:"from" doc:"Какой правка была до разбора"                                                                  enum:"допущение,столкновение"`
}

type ExchangeListedChangeView struct {
	N       int                      `json:"n"`
	At      string                   `json:"at"                doc:"Время правки строкой, как в файле правок"`
	By      string                   `json:"by"                doc:"Подпись человека или «агент»"`
	Action  string                   `json:"action"            doc:"Slug действия словаря действий, confirm, reject или pull"`
	State   *string                  `json:"state"             doc:"Статус: допущение, столкновение, подтверждено или отклонено; у правки человека, переноса и разбора — null"`
	Items   []ExchangeChangeItemView `json:"items"             doc:"Элементы правки по порядку: адрес, поле, вид и значения до и после"`
	Decided *ExchangeDecisionView    `json:"decided,omitempty" doc:"Разбор — только у разобранной правки"`
	Decides []int                    `json:"decides"           doc:"Номера правок, которые эта правка разобрала: у confirm и reject"`
}

type ExchangeMapChangesView struct {
	Map     string                     `json:"map"`
	Version int                        `json:"version" doc:"Версия журнала карты, та же, что у getMap"`
	Counts  ExchangeChangeCountsView   `json:"counts"  doc:"Правки всего журнала по статусам, без учёта отбора, кроме matched"`
	Changes []ExchangeListedChangeView `json:"changes"`
}

func (v *ExchangeMapChangesView) FromChanges(slug string, c *exchange.MapChanges) {
	*v = ExchangeMapChangesView{
		Map: slug, Version: c.Version, Counts: ExchangeChangeCountsView(c.Counts), Changes: make([]ExchangeListedChangeView, len(c.Changes)),
	}
	for i, ch := range c.Changes {
		v.Changes[i] = ExchangeListedChangeView{
			N: ch.N, At: ch.At, By: ch.By, Action: ch.Action, Items: itemViews(ch.Items), Decides: append([]int{}, ch.Decides...),
		}
		if ch.State != "" {
			state := ch.State
			v.Changes[i].State = &state
		}
		if ch.Decided != nil {
			v.Changes[i].Decided = &ExchangeDecisionView{N: ch.Decided.N, By: ch.Decided.By, At: ch.Decided.At, From: ch.Decided.From}
		}
	}
}

type ExchangeMapChangesOutput struct {
	Body struct {
		Data ExchangeMapChangesView `json:"data"`
		Page int                    `json:"page"`
		Size int                    `json:"size"`
	}
}

type ExchangeLoadMapInput struct {
	ID   string `doc:"ID проекта"                        maxLength:"64"  path:"id"`
	Map  string `doc:"Папка карты в docs/xpm"            maxLength:"100" path:"map" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
	Body struct {
		Mode      string                    `json:"mode"                 doc:"preview — показ, confirm — загрузка после «да» человека"                                            enum:"preview,confirm"`
		SeenFiles []ExchangeFingerprintView `json:"seen_files,omitempty" doc:"Файлы показа — files из ответа preview: name и sha256; нужны у confirm"                             maxItems:"32"`
	}
}

type ExchangeLoadStopView struct {
	Kind    string          `json:"kind"            doc:"element — перенос меняет элемент неразобранной правки, list — переставляет дорожки, которые переставляет и она"                                                                                      enum:"element,list"`
	Ref     string          `json:"ref"             doc:"Адрес элемента или дорожки"`
	Field   string          `json:"field,omitempty" doc:"Поле элемента; нет — элемент целиком"`
	Journal json.RawMessage `json:"journal"         doc:"Значение по журналу, у дорожки — сосед слева; null — значения нет или первое место"`
	File    json.RawMessage `json:"file"            doc:"Значение по файлу, у дорожки — сосед слева; null — значения нет или первое место"`
}

type ExchangeDivergenceView struct {
	FirstOwn int   `json:"first_own" doc:"Первая правка кабинета, которой нет в файлах"`
	Theirs   []int `json:"theirs"    doc:"Правки файлов после последней общей"`
}

type ExchangeLoadPlanView struct {
	Case          string                    `json:"case"                 doc:"Что можно сделать с файлами: unchanged, load, overwrite, load-or-overwrite, diverged, missing"                                                                                                                 enum:"unchanged,load,overwrite,load-or-overwrite,diverged,missing"`
	Files         []ExchangeFingerprintView `json:"files"                doc:"Файлы папки карты по порядку с отпечатком диска — seen_files подтверждения"`
	Losses        []ExchangeChangeItemView  `json:"losses"               doc:"Что пропадёт из кабинета: элементы и поля, которых в файлах нет"`
	New           []int                     `json:"new"                  doc:"Номера новых правок журнала файлов"`
	ChangedInside []int                     `json:"changed_inside"       doc:"Номера правок, которые есть и в кабинете, и в файлах, но изменены там: статус или элементы"`
	Transfer      []ExchangeChangeItemView  `json:"transfer"             doc:"Перенос: чем файл карты отличается от карты по журналу файлов; ляжет в журнал правкой pull перед следующей правкой"`
	Stop          *ExchangeLoadStopView     `json:"stop,omitempty"       doc:"Почему загрузить нельзя, хотя журналы позволяют"`
	Divergence    *ExchangeDivergenceView   `json:"divergence,omitempty" doc:"Чем разошлись журналы"`
	Findings      []ExchangeFindingView     `json:"findings"             doc:"Находки утилиты слоя без ошибок"`
	Loaded        *ExchangeStampView        `json:"loaded,omitempty"     doc:"Новая отметка загрузки: ответ на confirm, который загрузил карту"`
}

func (v *ExchangeLoadPlanView) FromReport(r *exchange.LoadPlanReport) {
	v.Case, v.New, v.ChangedInside = r.Case, r.New, r.ChangedInside
	v.Files = make([]ExchangeFingerprintView, len(r.Files))
	for i, f := range r.Files {
		v.Files[i] = ExchangeFingerprintView{Name: f.Name, SHA256: f.SHA256}
	}
	v.Losses, v.Transfer = itemViews(r.Losses), itemViews(r.Transfer)
	v.Findings = make([]ExchangeFindingView, len(r.Findings))
	for i, f := range r.Findings {
		v.Findings[i] = findingView(f)
	}
	if r.Stop != nil {
		v.Stop = &ExchangeLoadStopView{Kind: r.Stop.Kind, Ref: r.Stop.Ref, Field: r.Stop.Field, Journal: r.Stop.Journal, File: r.Stop.File}
	}
	if r.Divergence != nil {
		v.Divergence = &ExchangeDivergenceView{FirstOwn: r.Divergence.FirstOwn, Theirs: r.Divergence.Theirs}
	}
	if r.Loaded != nil {
		v.Loaded = &ExchangeStampView{By: r.Loaded.By, At: r.Loaded.At}
	}
}

// itemViews — элементы правки в ответе.
func itemViews(items []exchange.ChangeItem) []ExchangeChangeItemView {
	out := make([]ExchangeChangeItemView, len(items))
	for i, it := range items {
		out[i] = ExchangeChangeItemView{Ref: it.Ref, Field: it.Field, Op: it.Op, Before: it.Before, After: it.After}
	}
	return out
}

type ExchangeLoadMapOutput struct {
	Body struct {
		Data ExchangeLoadPlanView `json:"data"`
	}
}

// fingerprints — отпечатки файлов показа из тела запроса.
func fingerprints(files []ExchangeFingerprintView) []exchange.Fingerprint {
	out := make([]exchange.Fingerprint, len(files))
	for i, f := range files {
		out[i] = exchange.Fingerprint{Name: f.Name, SHA256: f.SHA256}
	}
	return out
}

type ExchangeDecideMapChangeInput struct {
	ID   string `doc:"ID проекта"                                                       maxLength:"64"  path:"id"`
	Map  string `doc:"Папка карты в docs/xpm"                                           maxLength:"100" path:"map" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
	N    int    `doc:"Номер столкновения в журнале карты"                               minimum:"1"     path:"n"`
	Body struct {
		Decision  string     `json:"decision"   doc:"confirm — взять пришедшее столкновения или принять допущение, reject — оставить действующее или вернуть допущение к before"                                                                                         enum:"confirm,reject"`
		SeenLoad  *time.Time `json:"seen_load"  doc:"Отметка загрузки, с которой открыт вид: folder.loaded.at из getMap, null — карту не загружали; сверяется до миллисекунды"`
		RequestID string     `json:"request_id" doc:"Ключ запроса — новый UUID на разбор: повтор с ним отдаёт записанный разбор"                                                                                                                                         format:"uuid"`
	}
}

type ExchangeDecideMapChangeOutput struct {
	Body struct {
		Data ExchangeDecideView `json:"data"`
	}
}

// ExchangeDecideView — ответ разбора столкновения: правка разбора и разобранное столкновение.
type ExchangeDecideView struct {
	ExchangeChangeResultView
	Decided ExchangeDecidedView `json:"decided" doc:"Разобранное столкновение: номер и статус после разбора"`
}

type ExchangeDecidedView struct {
	N     int    `json:"n"     doc:"Номер столкновения"`
	State string `json:"state" doc:"Статус после разбора"                   enum:"подтверждено,отклонено"`
}

func (v *ExchangeDecideView) FromOutput(o *exchange.DecideMapOutput) {
	v.ExchangeChangeResultView.FromOutput(&o.Change)
	v.Decided = ExchangeDecidedView{N: o.Decided, State: o.State}
}
