package layertool

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// writeOK — W_OK из access(2): пакет syscall его не называет.
const writeOK = 2

// Writable — может ли приложение писать в папку dir форка (путь от его корня), без пробной записи: нет прав на запись
// или диск только для чтения — ErrForkReadOnly; папки нет — nil, её видит сверка файлов; форк не открыть — отказы
// openFork, папку не открыть — отказ forkFileErr.
func (t *Tool) Writable(fork, dir string) error {
	r, err := t.openFork(fork)
	if err != nil {
		return err
	}
	return errors.Join(writable(r, dir), r.Close())
}

func writable(r *os.Root, dir string) error {
	d, err := r.Open(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return forkFileErr(dir, err)
	}
	err = syscall.Faccessat(int(d.Fd()), ".", writeOK, 0)
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS) {
		err = fmt.Errorf("%w: %s: %w", ErrForkReadOnly, dir, err)
	}
	return errors.Join(err, d.Close())
}
