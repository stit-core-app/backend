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
	// UpdateStrategy пишет путь проекта, если версия в базе — версия p, и проставляет p новые версию и время.
	UpdateStrategy(ctx context.Context, p *Project) error
	// List — встроенные проекты первыми, организации builtin — по их порядку, за ними по имени в порядке русского
	// алфавита, при равных именах — по организации.
	List(ctx context.Context, page paging.Page, builtin []string) ([]*Project, error)
	Count(ctx context.Context) (int, error)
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
	// Build — map.md карты slug, который собирает утилита слоя из файла карты source.
	Build(ctx context.Context, strategy, slug string, source []byte) ([]byte, error)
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
}

type Authorizer interface {
	CanConnectProject(ctx context.Context, caller identity.Identity) policy.Decision
	CanListProjects(ctx context.Context, caller identity.Identity) policy.Decision
}

type UsecaseDeps struct {
	fx.In

	Projects ProjectRepository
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

// ConnectProject — проект организации по пути к форку: новый — подключается, тот же путь — как есть, другой путь того же
// проекта — переносится на него. Путь хранится без ссылок: два пути к одному форку — один проект. Организация
// встроенного проекта — ErrBuiltInProject.
func (uc *Usecase) ConnectProject(ctx context.Context, in ConnectProjectInput) (*Project, error) {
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
	case existing.Strategy == strategy:
		return existing, nil
	}
	existing.Strategy = strategy
	if err := uc.d.Projects.UpdateStrategy(ctx, existing); err != nil {
		return nil, err
	}
	uc.d.Log.Info(ctx, "project moved to another path", "project_id", existing.ID)
	return existing, nil
}

// ListProjects — страница проектов устройства: встроенные первыми по порядку описи, за ними по имени, при равных именах
// — по организации; org — только проект этой организации: она ключ проекта, поэтому он один или его нет.
func (uc *Usecase) ListProjects(ctx context.Context, org string, page paging.Page) ([]*Project, int, error) {
	caller, ok := identity.From(ctx)
	if !ok {
		return nil, 0, &policy.ForbiddenError{Reason: "no identity"}
	}
	if d := uc.d.Policy.CanListProjects(ctx, caller); !d.IsAllowed {
		return nil, 0, &policy.ForbiddenError{Reason: d.Reason}
	}
	if org != "" {
		return uc.projectOf(ctx, org, page.Normalize())
	}
	total, err := uc.d.Projects.Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count projects: %w", err)
	}
	list, err := uc.d.Projects.List(ctx, page.Normalize(), uc.d.Builtin.Catalog().orgs())
	if err != nil {
		return nil, 0, fmt.Errorf("list projects: %w", err)
	}
	return list, total, nil
}

// projectOf — проект организации org страницей списка: он на первой странице, дальше пусто.
func (uc *Usecase) projectOf(ctx context.Context, org string, page paging.Page) ([]*Project, int, error) {
	p, err := uc.d.Projects.GetByOrg(ctx, org)
	if errors.Is(err, ErrNotFound) {
		return []*Project{}, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("get project by org: %w", err)
	}
	found := []*Project{p}
	return found[min(page.Offset(), len(found)):], len(found), nil
}
