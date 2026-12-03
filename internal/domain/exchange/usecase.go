package exchange

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"go.uber.org/fx"

	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/clockkit"
	"git.stit.tech/stit-core/golibinfra/logkit"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

// loader — кто загрузил карту, когда её грузит агент или «сборка»: отметка загрузки по схеме обмена.
const loader = "агент"

// Strategy — форк проекта: перечень карт и проверка карты утилитой слоя.
type Strategy interface {
	Maps(ctx context.Context, projectID string) ([]string, error)
	// Check — находки утилиты слоя и файлы карты того же чтения, что видела утилита; ошибки среди находок — ещё и
	// ErrLayerCheckFailed.
	Check(ctx context.Context, projectID, slug string) ([]Finding, []File, error)
	// CheckEdit — карта slug после правки проверена утилитой слоя на снимке форка, где файл карты — source, а файл
	// правок — changes: находки; ошибки среди них — ещё и ErrEditCheckFailed.
	CheckEdit(ctx context.Context, projectID, slug string, source, changes []byte) ([]Finding, error)
	// MergeFindings — прогон аудита run слит с находками карты slug помощником общей проверки на снимке форка, где файл
	// карты — source, а файл находок — findings из базы (nil — его нет); помощник не сливает — ErrFindingInvalid.
	MergeFindings(ctx context.Context, projectID, slug string, source, findings, run []byte) (*MergedFindings, error)
	// Rules — реестр правил утилиты слоя, которой читают форк проекта.
	Rules(ctx context.Context, projectID string) ([]Rule, error)
}

// Folders — папки карт проекта в базе.
type Folders interface {
	// Loaded — slug карт, чьи папки уже в базе.
	Loaded(ctx context.Context, projectID string) ([]string, error)
	// Record заводит папку карты с отпечатками файлов и отметкой загрузки в транзакции вызывающего.
	Record(ctx context.Context, projectID, slug string, files []File, stamp Stamp) error
	// List — папки карт проекта в базе по адресу карты.
	List(ctx context.Context, projectID string) ([]Folder, error)
	// BeginWrite открывает запись в карту slug проекта с вида, открытого после загрузки seen, в транзакции вызывающего:
	// папка — под замком, файлы сверены с диском и с выгрузкой базы files: файл, совпавший с выгрузкой, записало
	// приложение. Счётчик записей вырос. Ответ — отметка последней загрузки, nil — загрузки не было.
	BeginWrite(ctx context.Context, projectID, slug string, seen *time.Time, files MapExport) (*Stamp, error)
	// BeginFilesWrite — папка карты slug проекта под замком до конца транзакции вызывающего: true — файлы отстают от
	// базы.
	BeginFilesWrite(ctx context.Context, projectID, slug string) (bool, error)
	// WriteFiles пишет в папку проекта файлы карты из базы files и map.md утилиты слоя в транзакции вызывающего после
	// BeginFilesWrite; файлы, изменённые мимо приложения, не трогает — false.
	WriteFiles(ctx context.Context, projectID, slug string, files MapExport, at time.Time) (bool, error)
	// Behind — папки карт всех проектов, у которых файлы отстают от базы.
	Behind(ctx context.Context) ([]FolderKey, error)
	// WithFindings — папки карт всех проектов, у которых файл находок лежал при последней загрузке или записи.
	WithFindings(ctx context.Context) ([]FolderKey, error)
	// Files — файлы папки карты slug на диске с отпечатками по порядку файлов карты.
	Files(ctx context.Context, projectID, slug string) ([]DiskFile, error)
	// Browse — папка карты slug проекта и файлы её папки для показа: файлы карты и map.md, время изменения и сверка с
	// отпечатками папки; состояние папки — по этой сверке, файл, который не прочитан, отмечен. Нет папки —
	// ErrMapNotFound.
	Browse(ctx context.Context, projectID, slug string) (*FolderFiles, error)
	// OverwriteFiles заменяет файлы карты файлами из базы files в транзакции вызывающего — и изменённые мимо
	// приложения, — когда диск тот, что видели в показе (seen), иначе ErrPreviewStale.
	OverwriteFiles(ctx context.Context, projectID, slug string, files MapExport, seen []Fingerprint, at time.Time) error
	// Create заводит папку новой карты slug проекта в транзакции вызывающего: файлы отстают от базы. Проект в архиве —
	// ErrProjectArchived.
	Create(ctx context.Context, projectID, slug string) error
	// Reload запоминает загруженные файлы карты slug проекта в транзакции вызывающего: у папки — их отпечатки и новая
	// отметка загрузки stamp, файлы совпадают с базой.
	Reload(ctx context.Context, projectID, slug string, files []File, stamp Stamp) error
}

// Save — запись, подготовленная заранее: её зовут в транзакции загрузки.
type Save func(ctx context.Context) error

// MapRestorer — карта slug проекта из файла map.yaml: разбор и проверки — сразу, запись в базу — возвращённой Save.
type MapRestorer interface {
	PrepareMap(ctx context.Context, projectID, slug string, source []byte) (Save, error)
	// DeleteMap убирает карту slug проекта в транзакции вызывающего; её нет — ничего.
	DeleteMap(ctx context.Context, projectID, slug string) error
}

// JournalRestorer — журнал правок карты slug проекта из файла map.changes.yaml (nil — файла нет): разбор и проверки —
// сразу, запись в базу — возвращённой Save.
type JournalRestorer interface {
	PrepareJournal(ctx context.Context, projectID, slug string, source []byte) (Save, error)
	// DeleteJournal убирает журнал карты slug проекта с правками в транзакции вызывающего; его нет — ничего.
	DeleteJournal(ctx context.Context, projectID, slug string) error
}

// Findings — находки карт в базе: список, прогон аудита и ответ человека, файл находок из базы и из файла.
type Findings interface {
	// List — находки карты slug проекта: записи файла по его порядку, метки — за ними; прогоны аудита.
	List(ctx context.Context, projectID, slug string) (*MapFindings, error)
	// RunFile — прогон аудита in в форме run.json помощника слияния; не по форме — ErrFindingInvalid.
	RunFile(in SyncFindingsInput) ([]byte, error)
	// Sync — записи файла находок file, слитого с прогоном (nil — записей нет), заменяют записи файла карты в базе, метки
	// остаются; прогоны runs — с новым временем; в транзакции вызывающего. Ответ — находки после прогона и true, если
	// записи файла изменились.
	Sync(ctx context.Context, projectID, slug string, file []byte, runs []FindingRun) (*MapFindings, bool, error)
	// Answer — ответ in на находку с подписью by и временем at в транзакции вызывающего: находка после ответа и true,
	// если она изменилась. Находка последней проверки без ответа становится решением по машинной находке; acts — правила
	// с признаком act: их, как и ошибку проверки, ответом не закрывают — ErrFindingAnswerNotAllowed.
	Answer(ctx context.Context, in AnswerFindingInput, by, at string, acts []string) (*MapFinding, bool, error)
	// Check — итог последней проверки карты slug проекта; проверки не было — nil.
	Check(ctx context.Context, projectID, slug string) (*MapCheck, error)
	// RecordCheck запоминает итог проверки c, если файлы проверены на большем счётчике записей, чем запомненный итог:
	// метки «Нужна правка» у машинных находок, которых проверка больше не даёт, уходят.
	RecordCheck(ctx context.Context, projectID, slug string, c MapCheck) error
	// Export — файл находок карты из базы; записей нет — nil.
	Export(ctx context.Context, projectID, slug string) ([]byte, error)
	// PrepareFindings — находки карты из файла находок source (nil — файла нет): разбор и проверки — сразу, запись в базу
	// — возвращённой Save: находки — как в файле, метки уходят, прогоны аудита — по записям.
	PrepareFindings(ctx context.Context, projectID, slug string, source []byte) (Save, error)
	// Untouched — у карты в базе нет ни находок, ни прогонов аудита: файл находок в базу не брали.
	Untouched(ctx context.Context, projectID, slug string) (bool, error)
}

// MapReader — карта slug проекта из базы; Heads — имя и статус карт slugs по slug, без снимков файлов.
type MapReader interface {
	Map(ctx context.Context, projectID, slug string) (*Map, error)
	Heads(ctx context.Context, projectID string, slugs []string) (map[string]MapHead, error)
	// Refs — адреса элементов карты в базе; карты нет — ErrMapNotFound.
	Refs(ctx context.Context, projectID, slug string) ([]string, error)
	// Values — значения мест элементов items на карте slug проекта сейчас; nil — места на карте нет.
	Values(ctx context.Context, projectID, slug string, items []ChangeItem) ([]json.RawMessage, error)
	// Fields — поля первого уровня элемента вида kind по схеме слоя; вид без своего списка в файле карты — nil.
	Fields(kind string) []string
}

// CommentRestorer — ветки комментариев карты slug проекта из файла map.comments.yaml (nil — файла нет): разбор и
// проверки — сразу, запись в базу — возвращённой Save; удалённые раньше ветки уходят.
type CommentRestorer interface {
	PrepareComments(ctx context.Context, projectID, slug string, source []byte) (Save, error)
}

// CommentReader — ветки комментариев карты slug проекта из базы по отбору filter со счётчиками всех её веток; Head —
// сводка веток для опроса кабинета.
type CommentReader interface {
	Comments(ctx context.Context, projectID, slug string, filter CommentFilter) (*MapComments, error)
	Head(ctx context.Context, projectID, slug string) (CommentsHead, error)
}

// CommentWriter — записи веток комментариев в транзакции вызывающего и файл комментариев карты из базы.
type CommentWriter interface {
	// Recorded — ветка, которую начал или дописал ключ запроса requestID карты slug проекта; ключа нет — nil. Тело с
	// другим отпечатком hash — ErrRequestReused, ветку удалили — ErrCommentNotFound.
	Recorded(ctx context.Context, projectID, slug, requestID, hash string) (*CommentThread, error)
	// Post — новая ветка, номер — следующий в карте; запись не по схеме — ErrInvalidPost.
	Post(ctx context.Context, d CommentDraft) (*CommentThread, error)
	// Reply — запись в конец ветки d.N; ветки нет — ErrCommentNotFound, запись не по схеме — ErrInvalidPost.
	Reply(ctx context.Context, d CommentDraft) (*CommentThread, error)
	// SetState — ветка d.N решена или открыта снова; ветки нет — ErrCommentNotFound, уже в этом состоянии —
	// ErrAlreadyResolved или ErrNotResolved.
	SetState(ctx context.Context, d CommentDraft) (*CommentThread, error)
	// Delete — ветка d.N удалена с подписью и временем d; ветки нет или она уже удалена — ErrCommentNotFound.
	Delete(ctx context.Context, d CommentDraft) (*CommentThread, error)
	// Restore — удалённая ветка n вернулась с тем же номером и записями; её в базе нет — ErrRestoreUnavailable.
	Restore(ctx context.Context, projectID, slug string, n int) (*CommentThread, error)
	// File — файл комментариев карты из базы; веток у карты нет — nil.
	File(ctx context.Context, projectID, slug string) ([]byte, error)
}

// JournalReader — журнал правок карты slug проекта из базы; Heads — журналы карт slugs без правок по slug: версия,
// последняя правка и число неразобранных.
type JournalReader interface {
	Journal(ctx context.Context, projectID, slug string) (*Journal, error)
	// Changes — правки журнала карты в базе по порядку.
	Changes(ctx context.Context, projectID, slug string) ([]Change, error)
	// List — правки журнала карты по отбору filter страницей page, со счётчиками всего журнала; журнала нет —
	// ErrMapNotFound.
	List(ctx context.Context, projectID, slug string, filter ChangeFilter, page paging.Page) (*MapChanges, error)
	// FileJournal — журнал из файла правок source карты (nil — файла нет): правки по порядку, элементы действующих и
	// неразобранных правок; файл не разобрать — ErrInvalidMapFiles.
	FileJournal(ctx context.Context, projectID, slug string, source []byte) (*FileJournal, error)
	Heads(ctx context.Context, projectID string, slugs []string) (map[string]JournalHead, error)
	// Placed — элементы items с действующей правкой каждого места: последней из правок, с которых карта собирается
	// сейчас, что его меняла; nil — не меняла ни одна.
	Placed(ctx context.Context, projectID, slug string, items []ChangeItem) ([]PlacedItem, error)
}

// MapEditor — правка карты в базе: расчёт и проверки — сразу, запись карты — возвращённой Save.
type MapEditor interface {
	EditMap(ctx context.Context, in MapEditInput) (*MapEdit, error)
	// PlanView — перенос из файлов и элементы правки на карте, какой её видел автор (in.View); карту в базе не меняет:
	// Source и Save пусты.
	PlanView(ctx context.Context, in MapEditInput) (*MapEdit, error)
	// NewMap — новая карта проекта по окну «Добавить карту» с адресом мимо занятых taken; карта не по схеме или из
	// названия не выходит адрес — ErrInvalidMap.
	NewMap(ctx context.Context, projectID string, taken []string, in CreateMapInput) (*CreatedMap, error)
}

// MapPlanner — что загрузка файла карты сделает с картой в базе.
type MapPlanner interface {
	// LoadDiff — перенос: чем файл карты source отличается от карты, собранной из элементов journal действующих правок
	// журнала файлов, — и потери: удаления элементов и полей карты базы base, которых в source нет.
	LoadDiff(ctx context.Context, slug string, base, source []byte, journal []ChangeItem) (*LoadDiff, error)
}

// JournalWriter — журнал правок карты на запись.
type JournalWriter interface {
	// Replay — элементы действующих правок журнала карты slug проекта по порядку, адреса всех элементов журнала и
	// последняя правка с подписью by.
	Replay(ctx context.Context, projectID, slug, by string, at int) (*Replay, error)
	// Collides — элементы items, посчитанные на версии expected, пересекаются с правкой после неё: правка ляжет
	// столкновением.
	Collides(ctx context.Context, projectID, slug string, expected int, items []ChangeItem) (bool, error)
	// Decide записывает разбор столкновения в журнал карты под замком строки в транзакции вызывающего; повтор ключа
	// запроса отдаёт разбор, записанный по нему.
	Decide(ctx context.Context, in DecideInput) (*EditMapOutput, error)
	// Recorded — правка, записанная по ключу запроса requestID в журнал карты slug проекта, и версия сразу после неё;
	// nil — такой нет; тело с другим отпечатком hash — ErrRequestReused.
	Recorded(ctx context.Context, projectID, slug, requestID, hash string) (*EditMapOutput, error)
	// Record дописывает правки в журнал карты под замком строки в транзакции вызывающего и отдаёт последнюю — правку
	// запроса; повтор ключа запроса отдаёт правку, записанную по нему.
	Record(ctx context.Context, in RecordInput) (*EditMapOutput, error)
	// File — файл правок карты slug проекта в транзакции вызывающего: с правками, которые она записала.
	File(ctx context.Context, projectID, slug string) ([]byte, error)
	// Created — карта проекта, которую завёл ключ запроса requestID; ключа нет — пусто, тело с другим отпечатком hash —
	// ErrRequestReused.
	Created(ctx context.Context, projectID, requestID, hash string) (string, error)
}

// Signatures — подпись правки человека: имя его учётной записи.
type Signatures interface {
	Name(ctx context.Context, userID string) (string, error)
}

// Builtin — встроенные проекты приложения: их карты из образа и карта по умолчанию.
type Builtin interface {
	// Ensure заводит встроенные проекты и кладёт в их папки файлы карт описи, которых нет в базе: ID проектов по порядку
	// описи; пусто — встроенных проектов на этом устройстве нет.
	Ensure(ctx context.Context) ([]string, error)
	// Record заводит папку карты slug встроенного проекта с доступом по описи и загрузкой её файлов в транзакции
	// вызывающего.
	Record(ctx context.Context, projectID, slug string, files []File, stamp Stamp) error
	// Default — карта по умолчанию: встроенный проект и папка карты; nil — её нет в базе.
	Default(ctx context.Context) (*DefaultMap, error)
	// Stale — карты встроенного проекта, которые пора взять из образа заново: их не трогали после загрузки приложением
	// loader, а в описи их нет или их файлы в образе другие.
	Stale(ctx context.Context, projectID, loader string) ([]string, error)
	// BeginRetire — папка карты slug под замком в транзакции вызывающего: true — карту всё ещё пора взять заново.
	BeginRetire(ctx context.Context, projectID, slug, loader string) (bool, error)
	// Retire убирает папку карты slug из базы и её файлы с диска в транзакции вызывающего после BeginRetire.
	Retire(ctx context.Context, projectID, slug string) error
}

type Authorizer interface {
	CanLoadProject(ctx context.Context, caller identity.Identity) policy.Decision
	CanReadMaps(ctx context.Context, caller identity.Identity) policy.Decision
	CanEditMap(ctx context.Context, caller identity.Identity) policy.Decision
	CanOverwriteMap(ctx context.Context, caller identity.Identity) policy.Decision
	CanSyncFindings(ctx context.Context, caller identity.Identity) policy.Decision
}

type UsecaseDeps struct {
	fx.In

	Strategy   Strategy
	Folders    Folders
	Maps       MapRestorer
	Journals   JournalRestorer
	Comments   CommentRestorer
	Findings   Findings
	MapRead    MapReader
	Threads    CommentReader
	Posts      CommentWriter
	Journal    JournalReader
	Editor     MapEditor
	Planner    MapPlanner
	Changes    JournalWriter
	Signatures Signatures
	Builtin    Builtin
	Tx         pgkit.Transactor
	Clock      clockkit.Clock
	Policy     Authorizer
	Log        logkit.Logger
}

type Usecase struct {
	d UsecaseDeps
}

func NewUsecase(d UsecaseDeps) *Usecase {
	d.Log = d.Log.With("domain", "exchange")
	return &Usecase{d: d}
}

// LoadProject — «сборка»: карты форка, которых нет в базе, загружаются из файлов после проверки утилитой слоя, каждая
// своей транзакцией — журнал, карта, папка; карты в базе не меняются. Ошибка карты останавливает загрузку: карты до неё
// уже в базе, следующие ждут повтора; карта и причина отказа — в логе.
func (uc *Usecase) LoadProject(ctx context.Context, projectID string) (*LoadReport, error) {
	caller, ok := identity.From(ctx)
	if !ok {
		return nil, &policy.ForbiddenError{Reason: "no identity"}
	}
	if d := uc.d.Policy.CanLoadProject(ctx, caller); !d.IsAllowed {
		return nil, &policy.ForbiddenError{Reason: d.Reason}
	}
	slugs, err := uc.d.Strategy.Maps(ctx, projectID)
	if err != nil {
		return nil, err
	}
	loaded, err := uc.d.Folders.Loaded(ctx, projectID)
	if err != nil {
		return nil, err
	}
	report := &LoadReport{Maps: []MapLoad{}}
	for _, slug := range slugs {
		if slices.Contains(loaded, slug) {
			report.Maps = append(report.Maps, MapLoad{Slug: slug, Outcome: OutcomeInBase, Findings: []Finding{}})
			continue
		}
		findings, err := uc.load(ctx, projectID, slug)
		if err != nil {
			return nil, fmt.Errorf("map %s: %w", slug, err)
		}
		uc.d.Log.Info(ctx, "map loaded from files", "project_id", projectID, "map", slug)
		report.Maps = append(report.Maps, MapLoad{Slug: slug, Outcome: OutcomeLoaded, Findings: findings})
	}
	return report, nil
}

// ListMaps — страница карт проекта в базе по порядку папок: имя, статус, модальность, версия журнала, папка, отметка
// карты по умолчанию, последняя правка и число неразобранных; второе значение — сколько карт всего. Правок перечень не
// читает: карты страницы со снимками — одним запросом, модальность — из паспорта снимка, журналы без правок — другим
// запросом.
func (uc *Usecase) ListMaps(ctx context.Context, projectID string, page paging.Page) ([]MapCard, int, error) {
	if err := uc.authorizeRead(ctx); err != nil {
		return nil, 0, err
	}
	folders, err := uc.d.Folders.List(ctx, projectID)
	if err != nil {
		return nil, 0, err
	}
	def, err := uc.d.Builtin.Default(ctx)
	if err != nil {
		return nil, 0, err
	}
	page = page.Normalize()
	out, err := uc.cards(ctx, projectID, folders[min(page.Offset(), len(folders)):min(page.Offset()+page.Size, len(folders))], def)
	if err != nil {
		return nil, 0, err
	}
	return out, len(folders), nil
}

// cards — карточки папок shown проекта: имя, статус и модальность — одним чтением, журналы без правок — другим; у карты
// по умолчанию def — отметка.
func (uc *Usecase) cards(ctx context.Context, projectID string, shown []Folder, def *DefaultMap) ([]MapCard, error) {
	slugs := make([]string, len(shown))
	for i, f := range shown {
		slugs[i] = f.Slug
	}
	heads, err := uc.d.MapRead.Heads(ctx, projectID, slugs)
	if err != nil {
		return nil, err
	}
	journals, err := uc.d.Journal.Heads(ctx, projectID, slugs)
	if err != nil {
		return nil, err
	}
	out := make([]MapCard, 0, len(shown))
	for _, f := range shown {
		head, hasMap := heads[f.Slug]
		jh, hasJournal := journals[f.Slug]
		if !hasMap || !hasJournal {
			return nil, ErrMapNotFound
		}
		card := MapCard{
			Summary: MapSummary{
				Slug: f.Slug, Name: head.Name, Status: head.Status, Version: jh.Version, Folder: f,
				Default: isDefault(def, projectID, f.Slug),
			},
			Modality: head.Modality, Purpose: head.Purpose, Pending: jh.Pending,
		}
		if jh.Version > 0 {
			card.Last = &Edit{At: jh.At, By: jh.By}
		}
		out = append(out, card)
	}
	return out, nil
}

// isDefault — карта slug проекта projectID и есть карта по умолчанию def.
func isDefault(def *DefaultMap, projectID, slug string) bool {
	return def != nil && def.ProjectID == projectID && def.Folder.Slug == slug
}

// GetMap — карта slug проекта целиком: снимок файла и он же деревом для JSON, порядок списков, папка, версия,
// неразобранные правки, занятые элементы и отметка карты по умолчанию.
func (uc *Usecase) GetMap(ctx context.Context, projectID, slug string) (*MapView, error) {
	if err := uc.authorizeRead(ctx); err != nil {
		return nil, err
	}
	folders, err := uc.d.Folders.List(ctx, projectID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(folders, func(f Folder) bool { return f.Slug == slug })
	if i < 0 {
		return nil, ErrMapNotFound
	}
	def, err := uc.d.Builtin.Default(ctx)
	if err != nil {
		return nil, err
	}
	v, err := uc.view(ctx, projectID, folders[i])
	if err != nil {
		return nil, err
	}
	v.Summary.Default = isDefault(def, projectID, slug)
	return v, nil
}

func (uc *Usecase) authorizeRead(ctx context.Context) error {
	caller, ok := identity.From(ctx)
	if !ok {
		return &policy.ForbiddenError{Reason: "no identity"}
	}
	if d := uc.d.Policy.CanReadMaps(ctx, caller); !d.IsAllowed {
		return &policy.ForbiddenError{Reason: d.Reason}
	}
	return nil
}

// view — карта папки f: журнал и карта из базы. Журнал — первым: правка, записанная между чтениями, даёт вид со старой
// версией, и следующая правка с ним — 409, а не запись поверх того, чего автор не видел.
func (uc *Usecase) view(ctx context.Context, projectID string, f Folder) (*MapView, error) {
	j, err := uc.d.Journal.Journal(ctx, projectID, f.Slug)
	if err != nil {
		return nil, err
	}
	m, err := uc.d.MapRead.Map(ctx, projectID, f.Slug)
	if err != nil {
		return nil, err
	}
	pending := make([][]PlacedItem, len(j.Pending))
	for i, c := range j.Pending {
		pending[i] = c.Items
	}
	if err := uc.current(ctx, projectID, f.Slug, pending...); err != nil {
		return nil, err
	}
	comments, err := uc.d.Threads.Head(ctx, projectID, f.Slug)
	if err != nil {
		return nil, err
	}
	return &MapView{
		Summary: MapSummary{Slug: f.Slug, Name: m.Name, Status: m.Status, Version: j.Version, Folder: f},
		Source:  m.Source, Order: m.Order, Pending: j.Pending, Locked: j.Locked,
		Tree: m.Tree, Comments: comments,
	}, nil
}

// load — карта slug из файлов: проверка утилитой отдаёт файлы того же чтения, что видела, — они и лягут в базу. Разбор и
// проверки журнала, карты, комментариев и находок — до транзакции, в транзакции — только их запись и папка.
func (uc *Usecase) load(ctx context.Context, projectID, slug string) ([]Finding, error) {
	findings, files, err := uc.d.Strategy.Check(ctx, projectID, slug)
	if err != nil {
		uc.d.Log.Warn(ctx, "layer check refused the map", "project_id", projectID, "map", slug, "findings", len(findings),
			"error", err.Error())
		return nil, err
	}
	layer := "docs/xpm/" + slug + "/"
	saveJournal, err := uc.d.Journals.PrepareJournal(ctx, projectID, slug, data(files, layer+"map.changes.yaml"))
	if err != nil {
		return nil, err
	}
	saveMap, err := uc.d.Maps.PrepareMap(ctx, projectID, slug, data(files, layer+"map.yaml"))
	if err != nil {
		return nil, err
	}
	saveComments, err := uc.d.Comments.PrepareComments(ctx, projectID, slug, data(files, layer+"map.comments.yaml"))
	if err != nil {
		return nil, err
	}
	saveFindings, err := uc.d.Findings.PrepareFindings(ctx, projectID, slug, data(files, layer+"map.findings.yaml"))
	if err != nil {
		return nil, err
	}
	stamp := Stamp{By: loader, At: uc.d.Clock.Now()}
	return findings, uc.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		err := saveJournal(txCtx)
		if err == nil {
			err = saveMap(txCtx)
		}
		if err == nil {
			err = saveComments(txCtx)
		}
		if err == nil {
			err = saveFindings(txCtx)
		}
		if err == nil {
			err = uc.d.Folders.Record(txCtx, projectID, slug, files, stamp)
		}
		return err
	})
}

// data — содержимое файла name; nil — файла нет.
func data(files []File, name string) []byte {
	for _, f := range files {
		if f.Name == name && !f.Absent {
			return f.Data
		}
	}
	return nil
}
