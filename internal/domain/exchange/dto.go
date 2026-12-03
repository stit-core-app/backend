package exchange

import (
	"encoding/json"
	"time"
)

// File — файл карты от корня форка: содержимое или его нет.
type File struct {
	Name   string
	Data   []byte
	Absent bool
}

// Finding — находка утилиты слоя по карте: правило, тяжесть (error, warning, info), текст, файл, адрес элемента и
// поле; адреса или поля нет — пусто.
type Finding struct {
	Code     string
	Severity string
	Message  string
	File     string
	Ref      string
	Field    string
}

// Rule — правило реестра утилиты слоя: код, тяжесть (error, warning, info) и признак act — находку правила закрывает
// действие, а не ответ человека.
type Rule struct {
	Code     string
	Severity string
	Act      bool
}

// Stamp — отметка загрузки: кто и когда.
type Stamp struct {
	By string
	At time.Time
}

// Исход загрузки карты: загружена из файлов или уже в базе — «сборка» её не трогает.
const (
	OutcomeLoaded = "loaded"
	OutcomeInBase = "in-base"
)

// MapLoad — что загрузка сделала с картой: исход и находки утилиты слоя без ошибок.
type MapLoad struct {
	Slug     string
	Outcome  string
	Findings []Finding
}

// LoadReport — отчёт загрузки по картам форка в порядке перечня.
type LoadReport struct {
	Maps []MapLoad
}

// Folder — папка карты в базе: доступ, состояние файлов, отметка загрузки, время записи файлов из базы (nil — не
// записывались), пишет ли приложение файлы папки на этом устройстве и на каком счётчике записей в карту её файлы
// записаны или загружены.
type Folder struct {
	Slug            string
	Access          string
	ReadOnlyReason  string
	Sync            string
	Loaded          *Stamp
	WrittenAt       *time.Time
	FilesWrite      string
	WrittenRevision int
}

// Сверка файлов папки карты с базой, при которой файлы на диске — те, что записало или загрузило приложение: в порядке
// или отстают от базы.
const (
	SyncOK     = "ok"
	SyncBehind = "behind"
)

// Fingerprint — отпечаток файла папки карты: имя от корня форка и sha256 содержимого; файла нет — пусто.
type Fingerprint struct {
	Name   string
	SHA256 string
}

// DiskFile — файл папки карты на диске с отпечатком.
type DiskFile struct {
	File
	SHA256 string
}

// OverwriteMapFilesInput — перезапись файлов карты slug проекта из базы: без Confirm — показ, с ним — запись по
// отпечаткам Seen файлов, которые человек видел в показе.
type OverwriteMapFilesInput struct {
	ProjectID string
	Slug      string
	Confirm   bool
	Seen      []Fingerprint
}

// Состояния файла в показе перезаписи.
const (
	FileReplace = "replace" // содержимое заменится картой базы и пропадёт
	FileCreate  = "create"  // файла нет — он появится
	FileSame    = "same"    // файл уже такой, как в базе
	FileKeep    = "keep"    // приложение файл не пишет: он остаётся как есть
)

// OverwriteFile — файл папки карты в показе перезаписи: отпечаток диска и что с файлом станет.
type OverwriteFile struct {
	Fingerprint
	State string
}

// Группы дерева экрана «Файлы»: папка слоя карты и папка подготовки встреч.
const (
	GroupMap  = "map"
	GroupPrep = "prep"
)

// Кто пишет файл папки карты: кабинет после каждой правки, утилита слоя вместе с картой, агент, кабинет после проверки
// и ответов на находки.
const (
	WriterApp      = "app"
	WriterAppBuild = "app-build"
	WriterAgent    = "agent"
	WriterFindings = "findings"
)

// Состояние записи файла папки карты.
const (
	FileWritten    = "written"    // такой, каким кабинет его записал или загрузил, и база не впереди
	FileBehind     = "behind"     // база впереди: файл ещё не записан
	FileChanged    = "changed"    // изменён в обход кабинета
	FileMissing    = "missing"    // файла нет
	FileOutside    = "outside"    // файл пишет не кабинет
	FileUnchecked  = "unchecked"  // отпечатка у папки нет: сверить не с чем
	FileUnreadable = "unreadable" // не прочесть текстом: ссылка, не обычный файл, сверх предела, нет прав или не UTF-8
)

// BrowseFile — файл папки карты на диске для показа: файл с отпечатком, время изменения и сверка с отпечатком папки:
// Unreadable — файл есть, но не прочитан, Tracked — отпечаток у папки есть, Changed — на диске не то, что приложение
// записало или загрузило.
type BrowseFile struct {
	DiskFile
	ModTime    time.Time
	Unreadable bool
	Tracked    bool
	Changed    bool
}

// FolderFiles — папка карты и файлы её папки для показа по порядку; Behind — в базе есть записи, которых нет в файлах,
// Root — корень форка у человека (пусто — пути у человека нет).
type FolderFiles struct {
	Folder Folder
	Behind bool
	Root   string
	Files  []BrowseFile
}

// MapFileInfo — файл карты на экране «Файлы»: имя, путь от корня форка, роль, кто пишет, есть ли, размер и время
// изменения (содержимое не прочитано — nil), sha256 и состояние записи.
type MapFileInfo struct {
	Name     string
	Path     string
	Role     string
	Writer   string
	Exists   bool
	Size     *int64
	Modified *time.Time
	SHA256   string
	State    string
}

// FileGroup — папка дерева экрана «Файлы» и её файлы по порядку.
type FileGroup struct {
	ID    string
	Files []MapFileInfo
}

// MapFilesView — файлы карты в стратегии: адрес и имя карты, корень форка у человека (пусто — пути нет), папка карты с
// состоянием файлов по сверке с диском и дерево.
type MapFilesView struct {
	Slug   string
	Name   string
	Root   string
	Folder Folder
	Groups []FileGroup
}

// MapFileContent — файл карты текстом: сведения и содержимое.
type MapFileContent struct {
	MapFileInfo
	Text string
}

// OverwriteReport — показ перезаписи: Replaced — файлы, чьё содержимое пропадёт, Files — файлы папки по порядку,
// Written — файлы уже заменены (подтверждение).
type OverwriteReport struct {
	Replaced []string
	Files    []OverwriteFile
	Written  bool
}

// FolderKey — папка карты slug проекта.
type FolderKey struct {
	ProjectID string
	Slug      string
}

// Map — карта в базе: снимок файла map.yaml, имя и статус из паспорта, порядок списков файла и файл деревом для JSON.
type Map struct {
	Name   string
	Status string
	Source []byte
	Order  Order
	Tree   map[string]any
}

// Order — id частей каждого списка карты по порядку файла.
type Order struct {
	Stages    []string
	Channels  []string
	Nodes     []string
	Zones     []string
	Corridors []string
}

// Journal — журнал правок карты: версия, неразобранные правки и элементы, которые они держат.
type Journal struct {
	Version int
	Pending []Change
	Locked  []string
}

// JournalHead — журнал карты без правок: версия, время последней правки строкой как в файле и её автор (правок нет —
// пусто) и число неразобранных правок.
type JournalHead struct {
	Version int
	At      string
	By      string
	Pending int
}

// Change — неразобранная правка: номер, время строкой как в файле, автор, действие, статус, адреса элементов и сами
// элементы с их местами на карте.
type Change struct {
	N      int
	At     string
	By     string
	Action string
	State  string
	Refs   []string
	Items  []PlacedItem
}

// PlacedItem — элемент правки и его место на карте сейчас: значение места (nil — места на карте нет) и действующая
// правка — последняя, что его меняла (nil — не меняла ни одна).
type PlacedItem struct {
	ChangeItem
	Current json.RawMessage
	Behind  *ChangeStamp
}

// ChangeStamp — правка журнала: номер, подпись и время строкой как в файле.
type ChangeStamp struct {
	N  int
	By string
	At string
}

// ChangeFilter — отбор листа правок карты: статусы (пусто — все правки), адрес элемента (пусто — любой) и порядок — с
// последних (Desc) или с первых.
type ChangeFilter struct {
	States []string
	Ref    string
	Desc   bool
}

// MapChanges — лист правок карты: версия журнала, правки всего журнала по статусам и правки страницы.
type MapChanges struct {
	Version int
	Counts  ChangeCounts
	Changes []ListedChange
}

// ChangeCounts — правки журнала по статусам: Pending — неразобранные, Matched — под отбором без учёта страницы.
type ChangeCounts struct {
	Pending    int
	Assumed    int
	Collisions int
	Confirmed  int
	Rejected   int
	Matched    int
}

// ListedChange — правка листа: номер, время строкой как в файле, автор, действие, статус (пусто — нет), элементы,
// разбор (nil — не разобрана) и номера правок, которые она разобрала.
type ListedChange struct {
	N       int
	At      string
	By      string
	Action  string
	State   string
	Items   []ChangeItem
	Decided *ChangeDecision
	Decides []int
}

// ChangeDecision — разбор правки: номер правки confirm или reject, кто и когда; From — какой правка была до разбора,
// допущением или столкновением.
type ChangeDecision struct {
	N    int
	By   string
	At   string
	From string
}

// MapHead — имя, статус, модальность и цель карты из паспорта, без снимка файла; цели нет — пустая строка.
type MapHead struct {
	Name     string
	Status   string
	Modality string
	Purpose  string
}

// MapSummary — карта проекта в перечне: адрес, имя, статус, версия и папка; Default — карта по умолчанию.
type MapSummary struct {
	Slug    string
	Name    string
	Status  string
	Version int
	Folder  Folder
	Default bool
}

// Edit — последняя правка карты: время строкой как в файле и автор.
type Edit struct {
	At string
	By string
}

// MapCard — карта в перечне карт: сводка, модальность и цель из паспорта (цели нет — пустая строка), последняя правка
// (правок нет — nil) и число неразобранных правок.
type MapCard struct {
	Summary  MapSummary
	Modality string
	Purpose  string
	Last     *Edit
	Pending  int
}

// DefaultMap — карта по умолчанию: встроенный проект и папка карты.
type DefaultMap struct {
	ProjectID string
	Folder    Folder
}

// ChangeItem — изменение элемента карты в правке: адрес, поле первого уровня (пусто — элемент целиком), вид и значения
// до и после — JSON по схеме слоя, nil — значения нет; у перестановки — id соседа слева, null — первое место.
type ChangeItem struct {
	Ref    string
	Field  string
	Op     string
	Before json.RawMessage
	After  json.RawMessage
}

// EditMapInput — действие над картой slug проекта: действие словаря действий продукта, адрес элемента и поле, значение
// по схеме слоя; версия журнала и отметка загрузки (nil — загрузки не было), с которыми видели карту, и ключ запроса —
// UUID.
type EditMapInput struct {
	ProjectID string
	Slug      string
	Action    string
	Ref       string
	Field     string
	Value     json.RawMessage
	Expected  int
	Seen      *time.Time
	RequestID string
}

// EditMapOutput — записанная правка: номер, подпись, время, статус (у правки человека пусто — столкновение), элементы
// с местами на карте и версия журнала после неё; Replayed — правка, записанная раньше по тому же ключу запроса.
type EditMapOutput struct {
	N        int
	By       string
	At       string
	State    string
	Items    []PlacedItem
	Version  int
	Replayed bool
}

// MapEditInput — действие над картой из базы и журнал для сборки карты: элементы действующих правок по порядку и
// адреса всех элементов журнала; View — элементы карты, какой её видел автор; Incoming — элементы подтверждаемого
// столкновения; Restore — у отмены разбора элементы действующих правок без него: карта встаёт на собранную из них.
type MapEditInput struct {
	ProjectID string
	Slug      string
	Action    string
	Ref       string
	Field     string
	Value     json.RawMessage
	Undo      []ChangeItem
	Journal   []ChangeItem
	Taken     []string
	View      []ChangeItem
	Incoming  []ChangeItem
	Restore   []ChangeItem
}

// MapEdit — правка карты: перенос из файлов перед ней (пусто — журнал объяснял карту), её элементы, файл карты после
// правки и его запись в базу — её зовут в транзакции правки.
type MapEdit struct {
	Pull   []ChangeItem
	Items  []ChangeItem
	Source []byte
	Save   Save
}

// Replay — журнал карты для правки: элементы действующих правок по порядку, адреса всех элементов, какие в нём были,
// последняя правка того, кто правит (nil — его правок нет), версия журнала и элементы карты, какой её видел автор на
// своей версии (nil — он видел последнюю).
type Replay struct {
	Items   []ChangeItem
	Refs    []string
	Own     *OwnChange
	Version int
	View    []ChangeItem
}

// OwnChange — своя правка: номер, действие и элементы — их отменяет отмена. У разбора (confirm, reject) Restore —
// элементы действующих правок после его отмены: разобранная им правка снова неразобранная.
type OwnChange struct {
	N       int
	Action  string
	Items   []ChangeItem
	Restore []ChangeItem
}

// Draft — правка к записи в журнал: время по RFC 3339, подпись, действие и элементы.
type Draft struct {
	At     string
	By     string
	Action string
	Items  []ChangeItem
}

// RecordInput — правки в журнал карты slug проекта по порядку: отложенный перенос, за ним правка запроса. Expected —
// версия журнала, которую видел автор; RequestID — ключ запроса.
type RecordInput struct {
	ProjectID string
	Slug      string
	Expected  int
	RequestID string
	Hash      string // отпечаток тела запроса правки
	Drafts    []Draft
}

// MapView — карта целиком: перечень, снимок файла и он же деревом для JSON, порядок списков, неразобранные правки и
// занятые элементы.
type MapView struct {
	Summary  MapSummary
	Source   []byte
	Tree     map[string]any
	Order    Order
	Pending  []Change
	Locked   []string
	Comments CommentsHead
}

// CommentsHead — сводка веток комментариев карты для опроса кабинета: открытые и время последней перемены любой ветки
// (nil — веток нет); перемена — кабинет перечитывает комментарии.
type CommentsHead struct {
	Open      int
	ChangedAt *time.Time
}

// Виды элемента правки, по которым загрузка ищет остановку: по схеме общего контекста.
const (
	opAdd  = "добавление"
	opMove = "перестановка"
)

// LoadMapFolderInput — загрузка изменённых файлов карты slug проекта в базу: без Confirm — показ, с ним — запись по
// показу, файлы которого — Seen.
type LoadMapFolderInput struct {
	ProjectID string
	Slug      string
	Confirm   bool
	Seen      []Fingerprint
}

// Случаи плана загрузки файлов карты.
const (
	PlanUnchanged = "unchanged"         // файлы карты — те же, что в базе: загружать нечего
	PlanLoad      = "load"              // в файлах есть все правки базы и новые — их загружают
	PlanOverwrite = "overwrite"         // в базе есть все правки файлов и новые — файлы перезаписывают из базы
	PlanEither    = "load-or-overwrite" // правки те же, а файлы — нет: загрузить или перезаписать, решает человек
	PlanDiverged  = "diverged"          // в каждом журнале есть правки, которых нет в другом: нужно слияние
	PlanMissing   = "missing"           // файла карты нет: файлы перезаписывают из базы
)

// Виды остановки загрузки.
const (
	StopElement = "element" // перенос меняет элемент неразобранной правки
	StopList    = "list"    // перенос переставляет дорожки, а неразобранная правка их тоже переставляет
)

// LoadPlanReport — план загрузки файлов карты: случай; файлы папки с отпечатками диска — их подтверждают; потери —
// удаления элементов и полей карты базы, которых в файлах нет, их показывают первыми; номера новых правок журнала
// файлов и узнанных правок, изменённых внутри (статус, элементы); перенос — чем файл карты отличается от карты по
// журналу файлов, он ляжет в журнал перед следующей правкой; остановка, расхождение журналов и находки утилиты слоя.
// Loaded — отметка загрузки, когда карта загружена.
type LoadPlanReport struct {
	Case          string
	Files         []Fingerprint
	Losses        []ChangeItem
	New           []int
	ChangedInside []int
	Transfer      []ChangeItem
	Stop          *LoadStop
	Divergence    *Divergence
	Findings      []Finding
	Loaded        *Stamp
}

// LoadStop — почему загрузить нельзя, хотя журналы позволяют: элемент или дорожка, поле и оба значения — по журналу
// и по файлу (у дорожки — сосед слева, null — первое место).
type LoadStop struct {
	Kind    string
	Ref     string
	Field   string
	Journal json.RawMessage
	File    json.RawMessage
}

// Divergence — чем разошлись журналы: первая правка базы, которой нет в файлах, и правки файлов после последней общей.
type Divergence struct {
	FirstOwn int
	Theirs   []int
}

// FileJournal — журнал из файла правок карты: правки по порядку, элементы действующих правок — по ним собирается
// карта, — и элементы неразобранных.
type FileJournal struct {
	Changes []Change
	Items   []ChangeItem
	Pending []ChangeItem
}

// LoadDiff — что загрузка файла карты сделает с картой в базе: перенос — чем файл отличается от карты по журналу
// файлов — и потери: удаления элементов и полей карты базы, которых в файле нет.
type LoadDiff struct {
	Transfer []ChangeItem
	Losses   []ChangeItem
}

// CommentFilter — отбор веток комментариев карты: адрес элемента и состояние; пусто — любые.
type CommentFilter struct {
	Ref   string
	State string
}

// MapComments — ветки комментариев карты под отбором и счётчики всех её веток: открытые и решённые.
type MapComments struct {
	Open     int
	Resolved int
	Threads  []CommentThread
}

// CommentThread — ветка комментариев: номер в карте, адрес элемента и поле (пусто — весь элемент), состояние, кто
// решил (nil — не решена) и записи по порядку; Removed — элемента на карте нет.
type CommentThread struct {
	N        int
	Ref      string
	Field    string
	State    string
	Resolved *CommentStamp
	Posts    []CommentPost
	Removed  bool
}

// CommentPost — запись ветки: подпись, время строкой, как в файле, и текст.
type CommentPost struct {
	By   string
	At   string
	Text string
}

// CommentStamp — кто и когда решил ветку: подпись и время строкой.
type CommentStamp struct {
	By string
	At string
}

// DecideMapInput — разбор столкновения n в карте slug проекта: confirm — взять пришедшее, reject — оставить
// действующее; отметка загрузки, с которой видели карту (nil — загрузки не было), и ключ запроса — UUID.
type DecideMapInput struct {
	ProjectID string
	Slug      string
	N         int
	Decision  string
	Seen      *time.Time
	RequestID string
}

// DecideMapOutput — правка разбора и разобранное столкновение: его номер и статус после разбора.
type DecideMapOutput struct {
	Change  EditMapOutput
	Decided int
	State   string
}

// DecideInput — разбор столкновения N в журнал карты: правки по порядку — перенос из файлов, если он есть, и последней
// — правка разбора.
type DecideInput struct {
	ProjectID string
	Slug      string
	N         int
	RequestID string
	Hash      string // отпечаток тела запроса разбора
	Drafts    []Draft
}

// MapExport — файлы карты из базы, как они ложатся в папку карты: файл слоя Source, файл правок Changes и файл
// комментариев Comments (nil — такого файла нет), файл находок Findings (nil — записей нет, файла быть не должно).
type MapExport struct {
	Source   []byte
	Changes  []byte
	Comments []byte
	Findings []byte
}

// PostCommentInput — новая ветка карты Slug проекта у адреса Ref, поле Field (пусто — весь элемент), с текстом Text: вид
// открыт после загрузки Seen (nil — загрузки не было), RequestID — ключ запроса.
type PostCommentInput struct {
	ProjectID string
	Slug      string
	Ref       string
	Field     string
	Text      string
	Seen      *time.Time
	RequestID string
}

// ReplyCommentInput — ответ Text в ветку N карты Slug проекта с вида, открытого после загрузки Seen; RequestID — ключ
// запроса.
type ReplyCommentInput struct {
	ProjectID string
	Slug      string
	N         int
	Text      string
	Seen      *time.Time
	RequestID string
}

// CommentStateInput — ветка N карты Slug проекта решена или открыта снова (State) с вида, открытого после загрузки
// Seen.
type CommentStateInput struct {
	ProjectID string
	Slug      string
	N         int
	State     string
	Seen      *time.Time
}

// CommentDraft — запись ветки для домена комментариев: новая ветка — адрес и поле, ответ и состояние — номер; By и At —
// подпись и время записи, Hash — отпечаток тела запроса.
type CommentDraft struct {
	ProjectID string
	Slug      string
	N         int
	Ref       string
	Field     string
	Text      string
	State     string
	By        string
	At        string
	RequestID string
	Hash      string
}

// CommentRefInput — ветка N карты Slug проекта с вида, открытого после загрузки Seen: её удаляют или возвращают.
type CommentRefInput struct {
	ProjectID string
	Slug      string
	N         int
	Seen      *time.Time
}

// CreateMapInput — новая карта проекта по окну «Добавить карту»: название процесса и модальность, первый участник
// (пусто — «Потребитель»), цель, граница, контекст создания и парная карта другой модальности; RequestID — ключ запроса.
type CreateMapInput struct {
	ProjectID string
	Name      string
	Modality  string
	Actor     string
	Purpose   string
	Start     string
	End       string
	Context   string
	Pair      string
	RequestID string
}

// CreatedMap — новая карта до записи: адрес, элементы первой правки журнала — карта целиком, — файл карты и её запись в
// базу в транзакции вызывающего.
type CreatedMap struct {
	Slug   string
	Items  []ChangeItem
	Source []byte
	Save   Save
}
