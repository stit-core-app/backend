package module

import (
	"context"
	"fmt"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
)

// builtinAdapter — порт exchange Builtin к домену project: встроенные проекты и карта по умолчанию.
type builtinAdapter struct {
	projects *project.Trusted
}

func newBuiltinAdapter(p *project.Trusted) *builtinAdapter { return &builtinAdapter{projects: p} }

// Ensure — ID встроенных проектов по порядку описи, пусто — их нет. Любой отказ — встроенные проекты недоступны,
// остальное работает: причина — текстом для лога, без sentinel'ов project.
func (a *builtinAdapter) Ensure(ctx context.Context) ([]string, error) {
	list, err := a.projects.EnsureBuiltinProjects(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: built-in project: %s", exchange.ErrStrategyUnavailable, err.Error())
	}
	ids := make([]string, len(list))
	for i, p := range list {
		ids[i] = p.ID
	}
	return ids, nil
}

// Record — новая папка карты встроенного проекта с доступом по описи и загрузкой её файлов в транзакции вызывающего.
func (a *builtinAdapter) Record(ctx context.Context, projectID, slug string, files []exchange.File, stamp exchange.Stamp) error {
	disk := make([]project.MapFile, len(files))
	for i, f := range files {
		disk[i] = project.MapFile{Name: f.Name, Data: f.Data, Absent: f.Absent}
	}
	_, err := a.projects.RecordBuiltinMapFolder(ctx, projectID, slug, project.Fingerprints(disk),
		project.LoadStamp{By: stamp.By, At: stamp.At})
	return mapProjectErr(err)
}

// Stale — карты встроенного проекта, которые пора взять из образа заново.
func (a *builtinAdapter) Stale(ctx context.Context, projectID, loader string) ([]string, error) {
	slugs, err := a.projects.StaleBuiltinMaps(ctx, projectID, loader)
	return slugs, mapWriteErr(err)
}

// BeginRetire — папка карты под замком в транзакции вызывающего: true — карту всё ещё пора взять заново.
func (a *builtinAdapter) BeginRetire(ctx context.Context, projectID, slug, loader string) (bool, error) {
	due, err := a.projects.BeginRetireBuiltinMap(ctx, projectID, slug, loader)
	return due, mapWriteErr(err)
}

// Retire — папка карты уходит из базы, её файлы — с диска, в транзакции вызывающего.
func (a *builtinAdapter) Retire(ctx context.Context, projectID, slug string) error {
	return mapWriteErr(a.projects.RetireBuiltinMap(ctx, projectID, slug))
}

// Default — карта по умолчанию в типах exchange; nil — её нет в базе.
func (a *builtinAdapter) Default(ctx context.Context) (*exchange.DefaultMap, error) {
	d, err := a.projects.DefaultMap(ctx)
	if err != nil || d == nil {
		return nil, err
	}
	return &exchange.DefaultMap{ProjectID: d.Project.ID, Folder: folderOf(d.Folder)}, nil
}
