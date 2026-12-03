package project

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/fx"

	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/logkit"
)

type ProjectRepository interface {
	// Insert сохраняет проект и проставляет ему ID, версию и время.
	Insert(ctx context.Context, p *Project) error
	GetByID(ctx context.Context, id string) (*Project, error)
	GetByOrg(ctx context.Context, org string) (*Project, error)
	// Update пишет путь, описание и состояние проекта, если версия в базе — версия p, и проставляет p новые версию и
	// время.
	Update(ctx context.Context, p *Project) error
	// List — проекты в состоянии state (пусто — все): встроенные первыми, организации builtin — по их порядку, за ними
	// по имени в порядке русского алфавита, при равных именах — по организации.
	List(ctx context.Context, page paging.Page, builtin []string, state State) ([]*Project, error)
	// Counts — сколько проектов устройства в работе и в архиве.
	Counts(ctx context.Context) (StateCounts, error)
}

type MapFolderRepository interface {
	// Insert сохраняет папку и проставляет ей ID и время.
	Insert(ctx context.Context, f *MapFolder) error
	// GetForUpdate — папка карты slug проекта под замком строки до конца транзакции из ctx.
	GetForUpdate(ctx context.Context, projectID, slug string) (*MapFolder, error)
	// Update пишет отпечатки, счётчики, отметку загрузки и состояние папки и проставляет ей время.
	Update(ctx context.Context, f *MapFolder) error
	// List — папки карт проекта по адресу карты.
	List(ctx context.Context, projectID string) ([]*MapFolder, error)
	// ListBehind — папки карт всех проектов, у которых файлы отстают от базы, по проекту и адресу карты.
	ListBehind(ctx context.Context) ([]*MapFolder, error)
	// Delete убирает папку карты slug проекта в транзакции вызывающего; её нет — ничего.
	Delete(ctx context.Context, projectID, slug string) error
	// ListAll — папки карт всех проектов по проекту и адресу карты.
	ListAll(ctx context.Context) ([]*MapFolder, error)
}

// StrategyFork — форки стратегии в папке проектов.
type StrategyFork interface {
	// Inspect — путь к форку без ссылок: форк внутри папки проектов, формат его слоя знает утилита образа.
	Inspect(ctx context.Context, path string) (string, error)
	// Maps — slug карт форка по алфавиту.
	Maps(ctx context.Context, strategy string) ([]string, error)
	// ReadMap — файлы карты slug форка по порядку MapFiles: содержимое или его нет.
	ReadMap(ctx context.Context, strategy, slug string) ([]MapFile, error)
	// ReadFolder — файлы папки карты slug форка для показа по порядку FolderFiles: содержимое и время изменения или
	// файла нет.
	ReadFolder(ctx context.Context, strategy, slug string) ([]FolderFile, error)
	// Check — карта slug форка проверена утилитой слоя: находки и файлы карты по порядку MapFiles — те, что видела
	// утилита; ошибки среди находок — ещё и ErrLayerCheckFailed.
	Check(ctx context.Context, strategy, slug string) ([]Finding, []MapFile, error)
	// CheckEdit — карта slug форка проверена утилитой слоя, а файлы её папки edited — свои, не форка: находки; ошибки
	// среди них — ещё и ErrLayerCheckFailed.
	CheckEdit(ctx context.Context, strategy, slug string, edited []MapFile) ([]Finding, error)
	// Rules — реестр правил утилиты слоя образа, которой читают форк.
	Rules(ctx context.Context, strategy string) ([]Rule, error)
	// Build — map.md карты slug, который собирает утилита слоя из файла карты source.
	Build(ctx context.Context, strategy, slug string, source []byte) ([]byte, error)
	// MergeFindings — прогон аудита run слит с находками карты slug помощником общей проверки на снимке форка, где файл
	// карты — source, а файл находок — findings (nil — его нет); помощник не сливает — ErrMergeRefused.
	MergeFindings(ctx context.Context, strategy, slug string, source, findings, run []byte) (*MergedFindings, error)
	// Write кладёт файлы в форк: каждый — временным файлом в той же папке и переименованием, файл на диске — прежний
	// или новый целиком. seen — отпечатки диска, по которым сверили запись: файл, который с тех пор изменился, пропал
	// или появился, — ErrFilesChanged, и ничего не переименовано.
	Write(ctx context.Context, strategy string, files []MapFile, seen []Fingerprint) error
	// Sweep убирает временные файлы оборванной записи files форка, изменённые раньше before.
	Sweep(ctx context.Context, strategy string, files []string, before time.Time) error
	// WriteAccess — пишет ли приложение в папку карты slug форка на этом устройстве, без пробной записи; папка, которую не
	// проверить, — недоступна.
	WriteAccess(ctx context.Context, strategy, slug string) FilesWrite
}

// BuiltinMaps — встроенный проект образа: опись и файлы его карт.
type BuiltinMaps interface {
	// Catalog — опись встроенных проектов; пусто — их на этом устройстве нет.
	Catalog() BuiltinCatalog
	// Place кладёт в папку встроенного проекта организации org схемы слоя образа и файлы карт slugs из образа, чьей папки
	// там нет: лежащие файлы карт остаются как есть.
	Place(ctx context.Context, org string, slugs []string) error
	// Image — файлы карты slug описи организации org из образа по путям в папке проекта; nil — карты нет в описи.
	Image(org, slug string) []MapFile
}

// MapJournals — журналы карт проекта: сводка карт в перечне проектов.
type MapJournals interface {
	// Heads — журналы карт slugs проекта по slug: время последней правки строкой, как в файле (правок нет — пусто), и
	// число неразобранных правок; журналов, которых нет в базе, в ответе нет.
	Heads(ctx context.Context, projectID string, slugs []string) (map[string]JournalHead, error)
}

// JournalHead — журнал карты в сводке: время последней правки строкой, как в файле (правок нет — пусто), и число
// неразобранных правок.
type JournalHead struct {
	At      string
	Pending int
}

type Authorizer interface {
	CanConnectProject(ctx context.Context, caller identity.Identity) policy.Decision
	CanListProjects(ctx context.Context, caller identity.Identity) policy.Decision
	CanChangeProjectState(ctx context.Context, caller identity.Identity) policy.Decision
}

type UsecaseDeps struct {
	fx.In

	Projects ProjectRepository
	Folders  MapFolderRepository
	Journals MapJournals
	Fork     StrategyFork
	Builtin  BuiltinMaps
	Policy   Authorizer
	Log      logkit.Logger
}

type Usecase struct {
	d UsecaseDeps
}

func NewUsecase(d UsecaseDeps) *Usecase {
	d.Log = d.Log.With("domain", "project")
	return &Usecase{d: d}
}

// ConnectProject — проект организации по пути к форку карточкой перечня: новый — подключается, тот же путь — как есть,
// другой путь того же проекта — переносится на него. Путь хранится без ссылок: два пути к одному форку — один проект.
// Описание подключения заменяет прежнее, без описания прежнее остаётся. Организация встроенного проекта —
// ErrBuiltInProject.
func (uc *Usecase) ConnectProject(ctx context.Context, in ConnectProjectInput) (*ProjectCard, error) {
	p, err := uc.connect(ctx, in)
	if err != nil {
		return nil, err
	}
	cards, err := uc.cards(ctx, []*Project{p})
	if err != nil {
		return nil, err
	}
	return &cards[0], nil
}

// connect — проект организации по пути к форку: новый, как есть или с новыми путём и описанием.
func (uc *Usecase) connect(ctx context.Context, in ConnectProjectInput) (*Project, error) {
	caller, ok := identity.From(ctx)
	if !ok {
		return nil, &policy.ForbiddenError{Reason: "no identity"}
	}
	if d := uc.d.Policy.CanConnectProject(ctx, caller); !d.IsAllowed {
		return nil, &policy.ForbiddenError{Reason: d.Reason}
	}
	p, err := NewProject(in.Org, in.Name, in.Strategy)
	if err != nil {
		return nil, err
	}
	if err := p.Describe(in.Description); err != nil {
		return nil, err
	}
	strategy, err := uc.d.Fork.Inspect(ctx, p.Strategy)
	if err != nil {
		return nil, err
	}
	existing, err := uc.d.Projects.GetByOrg(ctx, p.Org)
	switch {
	case errors.Is(err, ErrNotFound):
		p.Strategy = strategy
		if err := uc.d.Projects.Insert(ctx, p); err != nil {
			return nil, err
		}
		uc.d.Log.Info(ctx, "project connected", "project_id", p.ID)
		return p, nil
	case err != nil:
		return nil, err
	case existing.Origin == OriginBuiltin:
		return nil, ErrBuiltInProject
	case existing.Strategy == strategy && (p.Description == "" || p.Description == existing.Description):
		return existing, nil
	}
	existing.Strategy = strategy
	if p.Description != "" {
		existing.Description = p.Description
	}
	if err := uc.d.Projects.Update(ctx, existing); err != nil {
		return nil, err
	}
	uc.d.Log.Info(ctx, "project path or description updated", "project_id", existing.ID)
	return existing, nil
}

// ListProjects — страница проектов устройства карточками: встроенные первыми по порядку описи, за ними по имени, при
// равных именах — по организации; org — только проект этой организации: она ключ проекта, поэтому он один или его нет;
// state — только проекты в этом состоянии, пусто — все. Total — сколько проектов под отбором, Counts — сколько всех
// проектов в работе и в архиве.
func (uc *Usecase) ListProjects(ctx context.Context, org string, state State, page paging.Page) (*ProjectList, error) {
	caller, ok := identity.From(ctx)
	if !ok {
		return nil, &policy.ForbiddenError{Reason: "no identity"}
	}
	if d := uc.d.Policy.CanListProjects(ctx, caller); !d.IsAllowed {
		return nil, &policy.ForbiddenError{Reason: d.Reason}
	}
	counts, err := uc.d.Projects.Counts(ctx)
	if err != nil {
		return nil, fmt.Errorf("count projects: %w", err)
	}
	list, total, err := uc.page(ctx, org, state, counts, page.Normalize())
	if err != nil {
		return nil, err
	}
	cards, err := uc.cards(ctx, list)
	if err != nil {
		return nil, err
	}
	return &ProjectList{Cards: cards, Total: total, Counts: counts}, nil
}

// page — страница проектов устройства в состоянии state и сколько их под отбором: по счётчикам counts, а с org — только
// проект этой организации.
func (uc *Usecase) page(ctx context.Context, org string, state State, counts StateCounts, page paging.Page) ([]*Project, int, error) {
	if org != "" {
		return uc.projectOf(ctx, org, state, page)
	}
	list, err := uc.d.Projects.List(ctx, page, uc.d.Builtin.Catalog().orgs(), state)
	if err != nil {
		return nil, 0, fmt.Errorf("list projects: %w", err)
	}
	return list, countOf(counts, state), nil
}

// projectOf — проект организации org в состоянии state страницей списка: он на первой странице, дальше пусто.
func (uc *Usecase) projectOf(ctx context.Context, org string, state State, page paging.Page) ([]*Project, int, error) {
	p, err := uc.d.Projects.GetByOrg(ctx, org)
	if errors.Is(err, ErrNotFound) {
		return []*Project{}, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("get project by org: %w", err)
	}
	found := []*Project{p}
	if state != "" && p.State != state {
		found = found[:0]
	}
	return found[min(page.Offset(), len(found)):], len(found), nil
}

// countOf — сколько проектов в состоянии state по счётчикам counts; пусто — всех.
func countOf(counts StateCounts, state State) int {
	switch state {
	case StateActive:
		return counts.Active
	case StateArchived:
		return counts.Archived
	}
	return counts.Active + counts.Archived
}

// ChangeProjectState — проект id в архив (archived) или в работу на этом устройстве, карточкой перечня: архив в файлы
// стратегии не пишется, карты проекта в архиве только читают. Проект уже в этом состоянии — та же карточка без записи;
// встроенный в архив не уходит — ErrBuiltInArchive; запись изменилась параллельно — ErrConcurrentUpdate.
func (uc *Usecase) ChangeProjectState(ctx context.Context, id string, archived bool) (*ProjectCard, error) {
	caller, ok := identity.From(ctx)
	if !ok {
		return nil, &policy.ForbiddenError{Reason: "no identity"}
	}
	if d := uc.d.Policy.CanChangeProjectState(ctx, caller); !d.IsAllowed {
		return nil, &policy.ForbiddenError{Reason: d.Reason}
	}
	p, err := uc.d.Projects.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if archived != (p.State == StateArchived) {
		if archived {
			err = p.Archive()
		} else {
			p.Unarchive()
		}
		if err == nil {
			err = uc.d.Projects.Update(ctx, p)
		}
		if err != nil {
			return nil, err
		}
		uc.d.Log.Info(ctx, "project state changed", "project_id", p.ID, "state", string(p.State))
	}
	cards, err := uc.cards(ctx, []*Project{p})
	if err != nil {
		return nil, err
	}
	return &cards[0], nil
}

// cards — проекты list карточками перечня: описание проекта; карт в работе — папки карт проекта в базе; неразобранные
// правки — по журналам всех его карт; последняя правка — самая поздняя из последних правок карт.
func (uc *Usecase) cards(ctx context.Context, list []*Project) ([]ProjectCard, error) {
	out := make([]ProjectCard, 0, len(list))
	for _, p := range list {
		folders, err := uc.d.Folders.List(ctx, p.ID)
		if err != nil {
			return nil, fmt.Errorf("list map folders: %w", err)
		}
		slugs := make([]string, len(folders))
		for i, f := range folders {
			slugs[i] = f.Slug
		}
		heads, err := uc.d.Journals.Heads(ctx, p.ID, slugs)
		if err != nil {
			return nil, fmt.Errorf("map journals: %w", err)
		}
		card := ProjectCard{Project: p, Description: p.Description, Maps: len(folders)}
		for _, slug := range slugs {
			card.Pending += heads[slug].Pending
			card.LastChangeAt = later(card.LastChangeAt, heads[slug].At)
		}
		out = append(out, card)
	}
	return out, nil
}

// later — из двух времён правки строкой, как в файле, — более позднее по времени, а не по строке; пустое — правки нет;
// при равных — первое.
func later(a, b string) string {
	if instant(b).After(instant(a)) {
		return b
	}
	return a
}

// instant — время правки строкой, как в файле; пустое — нулевое: раньше любой правки.
func instant(s string) time.Time {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	return time.Time{}
}
