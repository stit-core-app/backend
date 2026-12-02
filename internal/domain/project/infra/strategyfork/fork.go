// Package strategyfork — форки стратегии в папке проектов через утилиту слоя образа: путь без ссылок и сверка формата
// схем форка (layertool.VerifyFork).
package strategyfork

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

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
		return "", fmt.Errorf("%w: PROJECTS_DIR is not set", project.ErrStrategyUnavailable)
	}
	resolved, err := folder(path)
	if err == nil {
		err = f.tool.VerifyFork(ctx, resolved)
	}
	switch {
	case err == nil:
		return resolved, nil
	case errors.Is(err, layertool.ErrOutsideProjects):
		return "", fmt.Errorf("%w: %w", project.ErrOutsideProjects, err)
	case errors.Is(err, fs.ErrNotExist):
		return "", fmt.Errorf("%w: %w", project.ErrStrategyNotFound, err)
	case errors.Is(err, layertool.ErrFormatVersionMismatch), errors.Is(err, layertool.ErrForkFile):
		return "", fmt.Errorf("%w: %w", project.ErrFormatVersionMismatch, err)
	case errors.Is(err, fs.ErrPermission):
		return "", fmt.Errorf("%w: %w", project.ErrStrategyUnavailable, err)
	}
	return "", fmt.Errorf("strategy fork: %w", err)
}

// folder — путь без ссылок к папке; файл на месте папки — её нет.
func folder(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err == nil && !info.IsDir() {
		err = fmt.Errorf("%s is not a folder: %w", path, fs.ErrNotExist)
	}
	return resolved, err
}
