package exchange

import (
	"context"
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
	// папка — под замком, файлы сверены с диском и с выгрузкой базы — файлом карты source и файлом правок changes (nil —
	// его нет): файл, совпавший с выгрузкой, записало приложение. Счётчик записей вырос. Ответ — отметка последней
	// загрузки, nil — загрузки не было.
	BeginWrite(ctx context.Context, projectID, slug string, seen *time.Time, source, changes []byte) (*Stamp, error)
	// BeginFilesWrite — папка карты slug проекта под замком до конца транзакции вызывающего: true — файлы отстают от
	// базы.
	BeginFilesWrite(ctx context.Context, projectID, slug string) (bool, error)
	// WriteFiles пишет в папку проекта файл карты source, файл правок changes (nil — его нет) и map.md утилиты слоя в
	// транзакции вызывающего после BeginFilesWrite; файлы, изменённые мимо приложения, не трогает — false.
	WriteFiles(ctx context.Context, projectID, slug string, source, changes []byte, at time.Time) (bool, error)
	// Behind — папки карт всех проектов, у которых файлы отстают от базы.
	Behind(ctx context.Context) ([]FolderKey, error)
	// Files — файлы папки карты slug на диске с отпечатками по порядку файлов карты.
	Files(ctx context.Context, projectID, slug string) ([]DiskFile, error)
	// Browse — папка карты slug проекта и файлы её папки для показа: файлы карты и map.md, время изменения и сверка с
	// отпечатками папки; состояние папки — по этой сверке. Нет папки — ErrMapNotFound, файл не читается —
	// ErrUnreadableFile.
	Browse(ctx context.Context, projectID, slug string) (*FolderFiles, error)
	// OverwriteFiles заменяет файлы карты файлом source и файлом правок changes (nil — его нет) в транзакции
	// вызывающего — и изменённые мимо приложения, — когда диск тот, что видели в показе (seen), иначе ErrPreviewStale.
	OverwriteFiles(ctx context.Context, projectID, slug string, source, changes []byte, seen []Fingerprint, at time.Time) error
	// Reload запоминает загруженные файлы карты slug проекта в транзакции вызывающего: у папки — их отпечатки и новая
	// отметка загрузки stamp, файлы совпадают с базой.
	Reload(ctx context.Context, projectID, slug string, files []File, stamp Stamp) error
}

// Save — запись, подготовленная заранее: её зовут в транзакции загрузки.
type Save func(ctx context.Context) error

// MapRestorer — карта slug проекта из файла map.yaml: разбор и проверки — сразу, запись в базу — возвращённой Save.
type MapRestorer interface {
	PrepareMap(ctx context.Context, projectID, slug string, source []byte) (Save, error)
}

// JournalRestorer — журнал правок карты slug проекта из файла map.changes.yaml (nil — файла нет): разбор и проверки —
// сразу, запись в базу — возвращённой Save.
type JournalRestorer interface {
	PrepareJournal(ctx context.Context, projectID, slug string, source []byte) (Save, error)
}

// MapReader — карта slug проекта из базы; Heads — имя и статус карт slugs по slug, без снимков файлов.
type MapReader interface {
	Map(ctx context.Context, projectID, slug string) (*Map, error)
	Heads(ctx context.Context, projectID string, slugs []string) (map[string]MapHead, error)
}

// JournalReader — журнал правок карты slug проекта из базы; Heads — журналы карт slugs без правок по slug: версия,
// последняя правка и число неразобранных.
type JournalReader interface {
	Journal(ctx context.Context, projectID, slug string) (*Journal, error)
	// Changes — правки журнала карты в базе по порядку.
	Changes(ctx context.Context, projectID, slug string) ([]Change, error)
	// FileJournal — журнал из файла правок source карты (nil — файла нет): правки по порядку, элементы действующих и
	// неразобранных правок; файл не разобрать — ErrInvalidMapFiles.
	FileJournal(ctx context.Context, projectID, slug string, source []byte) (*FileJournal, error)
	Heads(ctx context.Context, projectID string, slugs []string) (map[string]JournalHead, error)
}

// MapEditor — правка карты в базе: расчёт и проверки — сразу, запись карты — возвращённой Save.
type MapEditor interface {
	EditMap(ctx context.Context, in MapEditInput) (*MapEdit, error)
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
	Replay(ctx context.Context, projectID, slug, by string) (*Replay, error)
	// Recorded — правка, записанная по ключу запроса requestID в журнал карты slug проекта, и версия сразу после неё;
	// nil — такой нет; тело с другим отпечатком hash — ErrRequestReused.
	Recorded(ctx context.Context, projectID, slug, requestID, hash string) (*EditMapOutput, error)
	// Record дописывает правки в журнал карты под замком строки в транзакции вызывающего и отдаёт последнюю — правку
	// запроса; повтор ключа запроса отдаёт правку, записанную по нему.
	Record(ctx context.Context, in RecordInput) (*EditMapOutput, error)
	// File — файл правок карты slug проекта в транзакции вызывающего: с правками, которые она записала.
	File(ctx context.Context, projectID, slug string) ([]byte, error)
}

// Signatures — подпись правки человека: имя его учётной записи.
type Signatures interface {
	Name(ctx context.Context, userID string) (string, error)
}

// Builtin — встроенный проект приложения: его карты из образа и карта по умолчанию.
type Builtin interface {
	// Ensure заводит встроенный проект и кладёт в его папку файлы карт описи, которых нет в базе: ID проекта; пусто —
	// встроенного проекта на этом устройстве нет.
	Ensure(ctx context.Context) (string, error)
	// Record заводит папку карты slug встроенного проекта с доступом по описи и загрузкой её файлов в транзакции
	// вызывающего.
	Record(ctx context.Context, projectID, slug string, files []File, stamp Stamp) error
	// Default — карта по умолчанию: встроенный проект, его организация и папка карты; nil — её нет в базе.
	Default(ctx context.Context) (*DefaultMap, error)
}

type Authorizer interface {
	CanLoadProject(ctx context.Context, caller identity.Identity) policy.Decision
	CanReadMaps(ctx context.Context, caller identity.Identity) policy.Decision
	CanEditMap(ctx context.Context, caller identity.Identity) policy.Decision
	CanOverwriteMap(ctx context.Context, caller identity.Identity) policy.Decision
}

type UsecaseDeps struct {
	fx.In

	Strategy   Strategy
	Folders    Folders
	Maps       MapRestorer
	Journals   JournalRestorer
	MapRead    MapReader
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

// ListMaps — страница карт проекта в базе: имя, статус, модальность, версия журнала, папка, последняя правка и число
// неразобранных; второе значение — сколько карт всего. Первой идёт карта по умолчанию: в проекте, где она не своя, —
// ссылкой на встроенный проект. Свои карты — по порядку папок. Правок перечень не читает: карты страницы со снимками —
// одним запросом на проект, модальность — из паспорта снимка, журналы без правок — другим запросом.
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
	link := 0
	if def != nil && def.ProjectID != projectID {
		link = 1
	}
	total := len(folders) + link
	page = page.Normalize()
	start, end := min(page.Offset(), total), min(page.Offset()+page.Size, total)
	out, err := uc.cards(ctx, projectID, folders[max(start-link, 0):max(end-link, 0)], def)
	if err != nil {
		return nil, 0, err
	}
	if link == 1 && start == 0 {
		linked, err := uc.cards(ctx, def.ProjectID, []Folder{def.Folder}, def)
		if err != nil {
			return nil, 0, err
		}
		linked[0].Link = &Link{ProjectID: def.ProjectID, Org: def.Org}
		out = append(linked, out...)
	}
	return out, total, nil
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
			Modality: head.Modality, Pending: jh.Pending,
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
	return &MapView{
		Summary: MapSummary{Slug: f.Slug, Name: m.Name, Status: m.Status, Version: j.Version, Folder: f},
		Source:  m.Source, Order: m.Order, Pending: j.Pending, Locked: j.Locked,
		Tree: m.Tree,
	}, nil
}

// load — карта slug из файлов: проверка утилитой отдаёт файлы того же чтения, что видела, — они и лягут в базу. Разбор и
// проверки журнала и карты — до транзакции, в транзакции — только запись журнала, карты и папки.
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
	stamp := Stamp{By: loader, At: uc.d.Clock.Now()}
	return findings, uc.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		err := saveJournal(txCtx)
		if err == nil {
			err = saveMap(txCtx)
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
