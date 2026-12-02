package layertool

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
)

// File — файл форка по пути от его корня через «/»: содержимое или Absent — файла нет.
type File struct {
	Name   string
	Data   []byte
	Absent bool
}

// Files — файлы форка по путям от его корня, в том же порядке: обычный файл не больше предела файла снимка или его
// нет. Ссылку, не файл и файл сверх предела не читает — ErrForkFile.
func (t *Tool) Files(fork string, names []string) ([]File, error) {
	r, err := t.openFork(fork)
	if err != nil {
		return nil, err
	}
	files, err := readFiles(r, names, t.cfg.MaxFile)
	return files, errors.Join(err, r.Close())
}

func readFiles(r *os.Root, names []string, limit int64) ([]File, error) {
	files := make([]File, 0, len(names))
	for _, name := range names {
		data, err := readRegular(r, name, limit)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			files = append(files, File{Name: name, Absent: true})
		case err != nil:
			return nil, err
		default:
			files = append(files, File{Name: name, Data: data})
		}
	}
	return files, nil
}

// Maps — slug карт форка по алфавиту: папки docs/xpm/<slug>/ с map.yaml. Папка не по образцу slug утилиты и ссылка
// вместо папки — не карта; map.yaml — ссылка или не файл — ErrForkFile. Нет docs/xpm — карт нет.
func (t *Tool) Maps(fork string) ([]string, error) {
	r, err := t.openFork(fork)
	if err != nil {
		return nil, err
	}
	slugs, err := listMaps(r)
	return slugs, errors.Join(err, r.Close())
}

func listMaps(r *os.Root) ([]string, error) {
	entries, err := fs.ReadDir(r.FS(), "docs/xpm")
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return []string{}, nil
	case err != nil:
		return nil, fmt.Errorf("layertool: %w", err)
	}
	slugs := []string{}
	for _, e := range entries {
		if !e.IsDir() || !slugPattern.MatchString(e.Name()) {
			continue
		}
		name := path.Join("docs/xpm", e.Name(), "map.yaml")
		info, err := r.Lstat(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return nil, fmt.Errorf("layertool: %w", err)
		case !info.Mode().IsRegular():
			return nil, fmt.Errorf("%w: %s is a link or not a regular file", ErrForkFile, name)
		}
		slugs = append(slugs, e.Name())
	}
	return slugs, nil
}
