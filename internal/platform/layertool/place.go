package layertool

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// skillsDir — папка скиллов в форке: схема формата лежит в форке по этому пути и по остатку пути — в копии утилиты.
const skillsDir = ".claude/skills/"

// Contains — путь строго внутри папки проектов утилиты, как её задали или с раскрытыми ссылками.
func (t *Tool) Contains(path string) bool {
	_, ok := t.relative(path)
	return ok
}

// Schemas — схемы форматов слоя из копии утилиты по их путям в форке, по ключу формата: папка с ними — форк того
// формата, что знает утилита.
func (t *Tool) Schemas() ([]File, error) {
	files := []File{}
	for _, key := range slices.Sorted(maps.Keys(t.manifest.Formats)) {
		name := t.manifest.Formats[key].Schema
		local, ok := strings.CutPrefix(name, skillsDir)
		if !ok || !filepath.IsLocal(local) {
			return nil, fmt.Errorf("layertool: %s schema %s is not under %s", key, name, skillsDir)
		}
		data, err := os.ReadFile(filepath.Join(t.cfg.ToolsDir, filepath.FromSlash(local)))
		if err != nil {
			return nil, fmt.Errorf("layertool: %s schema: %w", key, err)
		}
		files = append(files, File{Name: name, Data: data})
	}
	return files, nil
}

// MakeDirs создаёт в форке папки по путям от его корня вместе с недостающими родителями; лежащие остаются как есть.
func (t *Tool) MakeDirs(fork string, dirs []string) error {
	r, err := t.openFork(fork)
	if err != nil {
		return err
	}
	errs := []error{}
	for _, dir := range dirs {
		if path.Clean(dir) != dir {
			errs = append(errs, fmt.Errorf("layertool: make %s: not a folder of the fork", dir))
			continue
		}
		if err := r.MkdirAll(dir, 0o750); err != nil {
			errs = append(errs, forkFileErr(dir, err))
		}
	}
	return errors.Join(append(errs, r.Close())...)
}
