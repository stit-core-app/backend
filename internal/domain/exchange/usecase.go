package exchange

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	"go.uber.org/fx"

	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/clockkit"
	"git.stit.tech/stit-core/golibinfra/logkit"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

// loader — кто загрузил карту, когда её грузит агент или «сборка»: отметка загрузки по схеме обмена.
const loader = "агент"

// Strategy — форк проекта: перечень карт, файлы карты и проверка утилитой слоя.
type Strategy interface {
	Maps(ctx context.Context, projectID string) ([]string, error)
	Files(ctx context.Context, projectID, slug string) ([]File, error)
	// Check — находки утилиты слоя; ошибки среди них — ещё и ErrLayerCheckFailed.
	Check(ctx context.Context, projectID, slug string) ([]Finding, error)
}

// Folders — папки карт проекта в базе.
type Folders interface {
	// Loaded — slug карт, чьи папки уже в базе.
	Loaded(ctx context.Context, projectID string) ([]string, error)
	// Record заводит папку карты с отпечатками файлов и отметкой загрузки в транзакции вызывающего.
	Record(ctx context.Context, projectID, slug string, files []File, stamp Stamp) error
	// List — папки карт проекта в базе по адресу карты.
	List(ctx context.Context, projectID string) ([]Folder, error)
}

// MapRestorer — карта slug проекта из файла map.yaml в базе.
type MapRestorer interface {
	RestoreMap(ctx context.Context, projectID, slug string, source []byte) error
}

// JournalRestorer — журнал правок карты slug проекта из файла map.changes.yaml в базе; nil — файла нет.
type JournalRestorer interface {
	RestoreJournal(ctx context.Context, projectID, slug string, source []byte) error
}

// MapReader — карта slug проекта из базы.
type MapReader interface {
	Map(ctx context.Context, projectID, slug string) (*Map, error)
}

// JournalReader — журнал правок карты slug проекта из базы.
type JournalReader interface {
	Journal(ctx context.Context, projectID, slug string) (*Journal, error)
}

type Authorizer interface {
	CanLoadProject(ctx context.Context, caller identity.Identity) policy.Decision
	CanReadMaps(ctx context.Context, caller identity.Identity) policy.Decision
}

type UsecaseDeps struct {
	fx.In

	Strategy Strategy
	Folders  Folders
	Maps     MapRestorer
	Journals JournalRestorer
	MapRead  MapReader
	Journal  JournalReader
	Tx       pgkit.Transactor
	Clock    clockkit.Clock
	Policy   Authorizer
	Log      logkit.Logger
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
// уже в базе, следующие ждут повтора.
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

// ListMaps — карты проекта в базе по адресу: имя, статус, версия журнала и папка.
func (uc *Usecase) ListMaps(ctx context.Context, projectID string) ([]MapSummary, error) {
	if err := uc.authorizeRead(ctx); err != nil {
		return nil, err
	}
	folders, err := uc.d.Folders.List(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]MapSummary, 0, len(folders))
	for _, f := range folders {
		view, err := uc.view(ctx, projectID, f)
		if err != nil {
			return nil, err
		}
		out = append(out, view.Summary)
	}
	return out, nil
}

// GetMap — карта slug проекта целиком: снимок файла, порядок списков, папка, версия, неразобранные правки и занятые
// элементы.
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
	return uc.view(ctx, projectID, folders[i])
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

// view — карта папки f: карта и журнал из базы.
func (uc *Usecase) view(ctx context.Context, projectID string, f Folder) (*MapView, error) {
	m, err := uc.d.MapRead.Map(ctx, projectID, f.Slug)
	if err != nil {
		return nil, err
	}
	j, err := uc.d.Journal.Journal(ctx, projectID, f.Slug)
	if err != nil {
		return nil, err
	}
	return &MapView{
		Summary: MapSummary{Slug: f.Slug, Name: m.Name, Status: m.Status, Version: j.Version, Folder: f},
		Source:  m.Source, Order: m.Order, Pending: j.Pending, Locked: j.Locked,
	}, nil
}

// load — карта slug из файлов: файлы, проверка утилитой, те же файлы ещё раз, затем одна транзакция.
func (uc *Usecase) load(ctx context.Context, projectID, slug string) ([]Finding, error) {
	files, err := uc.d.Strategy.Files(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	findings, err := uc.d.Strategy.Check(ctx, projectID, slug)
	if err != nil {
		uc.d.Log.Warn(ctx, "layer check refused the map", "project_id", projectID, "map", slug, "findings", len(findings))
		return nil, err
	}
	again, err := uc.d.Strategy.Files(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	if !sameFiles(files, again) {
		return nil, ErrFilesChanged
	}
	stamp := Stamp{By: loader, At: uc.d.Clock.Now()}
	return findings, uc.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		layer := "docs/xpm/" + slug + "/"
		err := uc.d.Journals.RestoreJournal(txCtx, projectID, slug, data(files, layer+"map.changes.yaml"))
		if err == nil {
			err = uc.d.Maps.RestoreMap(txCtx, projectID, slug, data(files, layer+"map.yaml"))
		}
		if err == nil {
			err = uc.d.Folders.Record(txCtx, projectID, slug, files, stamp)
		}
		return err
	})
}

// sameFiles — те же файлы с тем же содержимым: проверка утилитой видела то, что ляжет в базу.
func sameFiles(a, b []File) bool {
	return slices.EqualFunc(a, b, func(x, y File) bool {
		return x.Name == y.Name && x.Absent == y.Absent && bytes.Equal(x.Data, y.Data)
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
