package layertool

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"time"
)

// File — файл форка по пути от его корня через «/»: содержимое или Absent — файла нет.
type File struct {
	Name   string
	Data   []byte
	Absent bool
}

// Stamped — файл форка и время его изменения из того же чтения; у файла, которого нет, времени нет. Err — файл есть, но
// не прочитан: ссылка, не обычный файл, сверх предела (ErrForkFile) или нет прав.
type Stamped struct {
	File
	ModTime time.Time
	Err     error
}

// Files — файлы форка по путям от его корня, в том же порядке: обычный файл не больше предела файла снимка или его
// нет. Ссылку, не файл и файл сверх предела не читает — ErrForkFile.
func (t *Tool) Files(fork string, names []string) ([]File, error) {
	stamped, err := t.Stamped(fork, names)
	if err != nil {
		return nil, err
	}
	files := make([]File, len(stamped))
	for i, s := range stamped {
		if s.Err != nil {
			return nil, s.Err
		}
		files[i] = s.File
	}
	return files, nil
}

// Stamped — файлы форка, как у Files, со временем изменения каждого; файл, который не прочитан, — с отказом в Err, а не
// отказом всего чтения.
func (t *Tool) Stamped(fork string, names []string) ([]Stamped, error) {
	r, err := t.openFork(fork)
	if err != nil {
		return nil, err
	}
	files := readFiles(r, names, t.cfg.MaxFile)
	return files, r.Close()
}

func readFiles(r *os.Root, names []string, limit int64) []Stamped {
	files := make([]Stamped, 0, len(names))
	for _, name := range names {
		data, info, err := readStat(r, name, limit)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			files = append(files, Stamped{File: File{Name: name, Absent: true}})
		case err != nil:
			files = append(files, Stamped{File: File{Name: name}, Err: err})
		default:
			files = append(files, Stamped{File: File{Name: name, Data: data}, ModTime: info.ModTime()})
		}
	}
	return files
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
	entries, err := readDir(r, "docs/xpm")
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return []string{}, nil
	case err != nil:
		return nil, err
	}
	slugs := []string{}
	for _, e := range entries {
		if !e.IsDir() || !validSlug(e.Name()) {
			continue
		}
		name := path.Join("docs/xpm", e.Name(), "map.yaml")
		info, err := r.Lstat(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return nil, forkFileErr(name, err)
		case !info.Mode().IsRegular():
			return nil, fmt.Errorf("%w: %s is a link or not a regular file", ErrForkFile, name)
		}
		slugs = append(slugs, e.Name())
	}
	return slugs, nil
}
