// Package strategyfork — форки стратегии в папке проектов через утилиту слоя образа: путь без ссылок и сверка формата
// схем форка (layertool.VerifyFork).
package strategyfork

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

// errNoProjects — папка проектов не задана.
var errNoProjects = fmt.Errorf("%w: PROJECTS_DIR is not set", project.ErrStrategyUnavailable)

type Fork struct {
	tool *layertool.Tool // nil — папка проектов не задана: подключить форк нельзя, сервис работает
}

// New — форки папки cfg.ProjectsDir; пустая — без папки проектов. Папка или утилита образа не годятся — ошибка
// старта.
func New(cfg layertool.Config) (project.StrategyFork, error) {
	if cfg.ProjectsDir == "" {
		return &Fork{}, nil
	}
	tool, err := layertool.New(cfg)
	if err != nil {
		return nil, fmt.Errorf("strategy fork: %w", err)
	}
	return &Fork{tool: tool}, nil
}

func (f *Fork) Inspect(ctx context.Context, path string) (string, error) {
	if f.tool == nil {
		return "", errNoProjects
	}
	resolved, err := f.tool.Fork(path)
	if err == nil {
		err = f.tool.VerifyFork(ctx, resolved)
	}
	if err == nil {
		return resolved, nil
	}
	// Папка без схем слоя — не форк: сверка отдаёт и «формат не тот», и «нет файла».
	if !errors.Is(err, fs.ErrNotExist) && (errors.Is(err, layertool.ErrFormatVersionMismatch) || errors.Is(err, layertool.ErrForkFile)) {
		return "", fmt.Errorf("%w: %w", project.ErrFormatVersionMismatch, err)
	}
	return "", forkErr(err)
}

func (f *Fork) Maps(_ context.Context, strategy string) ([]string, error) {
	if f.tool == nil {
		return nil, errNoProjects
	}
	slugs, err := f.tool.Maps(strategy)
	if err != nil {
		return nil, forkErr(err)
	}
	return slugs, nil
}

func (f *Fork) ReadMap(_ context.Context, strategy, slug string) ([]project.MapFile, error) {
	if f.tool == nil {
		return nil, errNoProjects
	}
	files, err := f.tool.Files(strategy, project.MapFiles(slug))
	if err != nil {
		return nil, forkErr(err)
	}
	return mapFiles(files), nil
}

// Check — карта slug форка проверена утилитой слоя: находки и файлы карты по порядку MapFiles из того же чтения, что
// снимок утилиты; ошибки среди находок — ещё и ErrLayerCheckFailed.
func (f *Fork) Check(ctx context.Context, strategy, slug string) ([]project.Finding, []project.MapFile, error) {
	if f.tool == nil {
		return nil, nil, errNoProjects
	}
	found, files, err := f.tool.Check(ctx, strategy, slug, project.MapFiles(slug))
	out := make([]project.Finding, 0, len(found))
	for _, x := range found {
		out = append(out, project.Finding{Code: x.Code, Severity: x.Severity, Message: x.Message, File: x.File})
	}
	switch {
	case err == nil:
		return out, mapFiles(files), nil
	case errors.Is(err, layertool.ErrLayerCheckFailed):
		return out, nil, fmt.Errorf("%w: %w", project.ErrLayerCheckFailed, err)
	case errors.Is(err, layertool.ErrLayerUtilityFailed):
		return nil, nil, fmt.Errorf("%w: %w", project.ErrLayerUtilityFailed, err)
	case errors.Is(err, layertool.ErrFormatVersionMismatch):
		return nil, nil, fmt.Errorf("%w: %w", project.ErrFormatVersionMismatch, err)
	case errors.Is(err, layertool.ErrInvalidSlug):
		return nil, nil, fmt.Errorf("%w: %w", project.ErrInvalidMapFolder, err)
	}
	return nil, nil, forkErr(err)
}

// mapFiles — файлы форка в файлы карты домена.
func mapFiles(files []layertool.File) []project.MapFile {
	out := make([]project.MapFile, len(files))
	for i, file := range files {
		out[i] = project.MapFile{Name: file.Name, Data: file.Data, Absent: file.Absent}
	}
	return out
}

// forkErr — отказ папки проектов: форк вне её или пропал, файл карты не читается, нет прав.
func forkErr(err error) error {
	switch {
	case errors.Is(err, layertool.ErrOutsideProjects):
		return fmt.Errorf("%w: %w", project.ErrOutsideProjects, err)
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%w: %w", project.ErrStrategyNotFound, err)
	case errors.Is(err, layertool.ErrForkFile):
		return fmt.Errorf("%w: %w", project.ErrUnreadableMapFile, err)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("%w: %w", project.ErrStrategyUnavailable, err)
	}
	return fmt.Errorf("strategy fork: %w", err)
}
