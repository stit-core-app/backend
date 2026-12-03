package layertool

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Build — map.md карты slug, который собирает build утилиты из файла карты source: утилита работает на снимке, где
// только этот файл, после сверки схем форка (VerifyFork). Карта не собралась — ErrLayerUtilityFailed с причиной.
func (t *Tool) Build(ctx context.Context, fork, slug string, source []byte) ([]byte, error) {
	if !validSlug(slug) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidSlug, slug)
	}
	r, err := t.openFork(fork)
	if err != nil {
		return nil, err
	}
	err = t.verify(ctx, r)
	if err = errors.Join(err, r.Close()); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(t.cfg.TempDir, "layertool-")
	if err != nil {
		return nil, fmt.Errorf("layertool: snapshot: %w", err)
	}
	md, err := t.build(ctx, dir, slug, source)
	return md, errors.Join(err, os.RemoveAll(dir))
}

func (t *Tool) build(ctx context.Context, dir, slug string, source []byte) ([]byte, error) {
	folder := filepath.Join(dir, "docs", "xpm", slug)
	mapFile := filepath.Join(folder, "map.yaml")
	err := errors.Join(os.MkdirAll(folder, 0o700), os.WriteFile(mapFile, source, 0o600))
	if err == nil {
		err = t.runBuild(ctx, dir, mapFile)
	}
	var md []byte
	if err == nil {
		if md, err = fs.ReadFile(os.DirFS(folder), "map.md"); err != nil {
			err = fmt.Errorf("%w: build: %w", ErrLayerUtilityFailed, err)
		}
	}
	switch {
	case err != nil:
		return nil, err
	case int64(len(md)) > t.cfg.MaxFile:
		return nil, fmt.Errorf("%w: build: map.md is over %d bytes", ErrLayerUtilityFailed, t.cfg.MaxFile)
	}
	return md, nil
}

// runBuild — build утилиты по карте mapFile снимка dir: код не 0 — ErrLayerUtilityFailed с последней строкой вывода.
func (t *Tool) runBuild(ctx context.Context, dir, mapFile string) error {
	ctx, cancel := context.WithTimeout(ctx, t.cfg.Timeout)
	defer cancel()
	script := filepath.Join(t.cfg.ToolsDir, "xpm-deep-dive", "scripts", "xpm.py")
	out := &capped{limit: t.cfg.MaxStdout}
	cmd := exec.CommandContext(ctx, t.cfg.Python, "-I", "-B", script, "build", "--repo", dir, mapFile) //nolint:gosec // G204: Python и скрипт — из конфигурации образа, снимок — своя временная папка, slug — по образцу; shell нет
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = dir, utilityEnv, out, out, waitDelay
	err := cmd.Run()
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("%w: build: %w", ErrLayerUtilityFailed, ctx.Err())
	case err != nil:
		return fmt.Errorf("%w: build: %w: %s", ErrLayerUtilityFailed, err, reason(out.buf.String()))
	}
	return nil
}

// Write кладёт файлы в форк: каждый — временным файлом в той же папке и переименованием, так что файл на диске —
// прежний или новый целиком. Сначала пишутся и сбрасываются на диск все временные файлы, потом идут переименования и
// сброс папок на диск; на сбое до переименований временные файлы убираются, отказ сброса папок — в лог: файлы уже на
// месте. Файл с тем же содержимым не переписывается, права прежнего файла остаются, новый файл — с правами первого
// файла записи в той же папке, который уже есть, иначе 0644; папки файлов уже есть. Файл с Absent — файла быть не
// должно: он удаляется после переименований, его и так нет — ничего. seen — sha256 файлов на диске, по которым сверили
// запись (пусто — файла не было): файл, который с тех пор изменился, пропал или появился, — ErrFileChanged до
// переименований.
func (t *Tool) Write(ctx context.Context, fork string, files []File, seen map[string]string) error {
	r, err := t.openFork(fork)
	if err != nil {
		return err
	}
	return errors.Join(t.write(ctx, r, files, seen), r.Close())
}

// staged — временный файл, готовый встать на место name.
type staged struct{ tmp, name string }

func (t *Tool) write(ctx context.Context, r *os.Root, files []File, seen map[string]string) error {
	var ready []staged
	var gone []string
	modes := map[string]fs.FileMode{}
	for _, f := range files {
		if f.Absent {
			name, err := removal(r, f.Name)
			if err != nil {
				return errors.Join(err, unstage(r, ready))
			}
			if name != "" {
				gone = append(gone, name)
			}
			continue
		}
		s, err := stage(r, f, modes)
		if s != nil {
			ready = append(ready, *s)
		}
		if err != nil {
			return errors.Join(err, unstage(r, ready))
		}
	}
	// Сверка — сразу перед переименованиями: файл, сохранённый мимо приложения, пока собирался map.md и писались
	// временные файлы, не затирается.
	written := append(targets(ready), gone...)
	for _, name := range written {
		if err := unchanged(r, name, seen); err != nil {
			return errors.Join(err, unstage(r, ready))
		}
	}
	for i, s := range ready {
		if err := r.Rename(s.tmp, s.name); err != nil {
			return errors.Join(fmt.Errorf("layertool: write %s: %w", s.name, err), unstage(r, ready[i:]))
		}
	}
	for _, name := range gone {
		if err := r.Remove(name); err != nil {
			return fmt.Errorf("layertool: remove %s: %w", name, err)
		}
	}
	dirs := []string{}
	for _, name := range written {
		if dir := path.Dir(name); !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	errs := []error{}
	for _, dir := range dirs {
		// Папка — на диск после переименований: без этого сбой питания вернул бы прежнее имя. Методы nil *os.File
		// отдают ErrInvalid, поэтому отказ Open — тоже ошибка.
		d, err := r.Open(dir)
		errs = append(errs, err, t.syncDir(d), d.Close())
	}
	if err := errors.Join(errs...); err != nil {
		// Отказ записи оставил бы файлы, которые уже на месте, неотмеченными у папки карты.
		t.cfg.Log.Warn(ctx, "layertool: written files are in place, their folder is not synced to disk", "error", err)
	}
	return nil
}

// stage — временный файл с содержимым f рядом с ним, сброшенный на диск; nil — файл на месте уже такой. Временный файл,
// который не дописался, возвращается вместе с ошибкой: его убирает unstage. modes — права первого файла записи, который
// уже есть, по папкам: с ними пишется новый файл той же папки.
func stage(r *os.Root, f File, modes map[string]fs.FileMode) (*staged, error) {
	if path.Clean(f.Name) != f.Name {
		return nil, fmt.Errorf("layertool: write %s: not a file of the fork to write", f.Name)
	}
	dir := path.Dir(f.Name)
	mode := cmp.Or(modes[dir], 0o644)
	switch info, err := r.Stat(f.Name); {
	case err == nil && info.Mode().IsRegular():
		mode = info.Mode().Perm()
		modes[dir] = cmp.Or(modes[dir], mode)
		old, err := r.ReadFile(f.Name)
		if err == nil && bytes.Equal(old, f.Data) {
			return nil, nil
		}
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return nil, writeErr(f.Name, err)
	}
	// Папки новой карты на диске ещё нет: её заводит первая запись файлов карты.
	if err := r.MkdirAll(dir, 0o750); err != nil {
		return nil, writeErr(f.Name, err)
	}
	tmp := tempName(f.Name)
	h, err := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, writeErr(f.Name, err)
	}
	_, err = h.Write(f.Data)
	return &staged{tmp: tmp, name: f.Name}, writeErr(f.Name, errors.Join(err, h.Chmod(mode), h.Sync(), h.Close()))
}

// targets — места временных файлов ready по порядку.
func targets(ready []staged) []string {
	out := make([]string, len(ready))
	for i, s := range ready {
		out[i] = s.name
	}
	return out
}

// removal — файл name, которого быть не должно: его имя, если на диске что-то есть; "" — его и так нет.
func removal(r *os.Root, name string) (string, error) {
	if path.Clean(name) != name {
		return "", fmt.Errorf("layertool: write %s: not a file of the fork to write", name)
	}
	switch _, err := r.Lstat(name); {
	case errors.Is(err, fs.ErrNotExist):
		return "", nil
	case err != nil:
		return "", writeErr(name, err)
	}
	return name, nil
}

// writeErr — отказ записи файла name; nil — нет отказа.
func writeErr(name string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("layertool: write %s: %w", name, err)
}

// unstage убирает временные файлы, которые не встали на место.
func unstage(r *os.Root, ready []staged) error {
	errs := []error{}
	for _, s := range ready {
		errs = append(errs, r.Remove(s.tmp))
	}
	return errors.Join(errs...)
}

// unchanged — файл name на диске тот, по которому сверили запись (seen: sha256, пусто — файла не было); файла нет в
// seen — его не сверяли.
func unchanged(r *os.Root, name string, seen map[string]string) error {
	want, compared := seen[name]
	if !compared {
		return nil
	}
	data, err := r.ReadFile(name)
	switch {
	case errors.Is(err, fs.ErrNotExist) && want == "", err == nil && sha256Hex(data) == want:
		return nil
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return writeErr(name, err)
	}
	return fmt.Errorf("%w: %s", ErrFileChanged, name)
}

// sha256Hex — отпечаток содержимого, как его хранит папка карты: sha256 шестнадцатеричной строкой.
func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// base32 — алфавит rand.Text: им написана случайная часть имени временного файла.
const base32 = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"

// tempName — временный файл записи name рядом с ним: «.<имя>.<rand.Text()>.tmp».
func tempName(name string) string {
	return path.Join(path.Dir(name), "."+path.Base(name)+"."+rand.Text()+".tmp")
}

// isTemp — entry назван, как tempName называет временный файл записи файла base.
func isTemp(entry, base string) bool {
	rest, prefixed := strings.CutPrefix(entry, "."+base+".")
	rest, suffixed := strings.CutSuffix(rest, ".tmp")
	return prefixed && suffixed && len(rest) >= 26 && strings.Trim(rest, base32) == ""
}

// Sweep убирает в форке временные файлы записи files, которые остались от оборванной записи: имя — по образцу
// временного файла этого файла, файл обычный и изменён раньше before. Чужие файлы и ссылки не трогает.
func (t *Tool) Sweep(fork string, files []string, before time.Time) error {
	r, err := t.openFork(fork)
	if err != nil {
		return err
	}
	return errors.Join(sweep(r, files, before), r.Close())
}

func sweep(r *os.Root, files []string, before time.Time) error {
	errs := []error{}
	for _, name := range files {
		dir := path.Dir(name)
		entries, err := fs.ReadDir(r.FS(), dir)
		if errors.Is(err, fs.ErrNotExist) {
			// Папки новой карты ещё нет: подметать нечего, её заводит запись.
			continue
		}
		errs = append(errs, writeErr(name, err))
		for _, e := range entries {
			info, err := e.Info()
			if err == nil && info.Mode().IsRegular() && info.ModTime().Before(before) && isTemp(e.Name(), path.Base(name)) {
				errs = append(errs, writeErr(name, r.Remove(path.Join(dir, e.Name()))))
			}
		}
	}
	return errors.Join(errs...)
}
