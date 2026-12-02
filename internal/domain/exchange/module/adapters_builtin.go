package module

import (
	"context"
	"fmt"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
)

// builtinAdapter — порт exchange Builtin к домену project: встроенный проект и карта по умолчанию.
type builtinAdapter struct {
	projects *project.Trusted
}

func newBuiltinAdapter(p *project.Trusted) *builtinAdapter { return &builtinAdapter{projects: p} }

// Ensure — ID встроенного проекта, пусто — его нет. Любой отказ — встроенный проект недоступен, остальное работает:
// причина — текстом для лога, без sentinel'ов project.
func (a *builtinAdapter) Ensure(ctx context.Context) (string, error) {
	p, err := a.projects.EnsureBuiltinProject(ctx)
	if err != nil {
		return "", fmt.Errorf("%w: built-in project: %s", exchange.ErrStrategyUnavailable, err.Error())
	}
	if p == nil {
		return "", nil
	}
	return p.ID, nil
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

// Default — карта по умолчанию в типах exchange; nil — её нет в базе.
func (a *builtinAdapter) Default(ctx context.Context) (*exchange.DefaultMap, error) {
	d, err := a.projects.DefaultMap(ctx)
	if err != nil || d == nil {
		return nil, err
	}
	return &exchange.DefaultMap{ProjectID: d.Project.ID, Org: d.Project.Org, Folder: folderOf(d.Folder)}, nil
}
