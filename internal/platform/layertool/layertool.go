// Package layertool — утилита слоя КПО из образа (копия layer-tools/, в образе /opt/layer-tools): проверка карты форка
// стратегии подпроцессом без shell на снимке файлов форка и сверка формата схем форка с тем, что знает утилита.
package layertool

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"git.stit.tech/stit-core/golibinfra/logkit"
)

// Config — папка проектов и утилита; нули — значения образа.
type Config struct {
	ProjectsDir string // абсолютный путь, не корень файловой системы: форки стратегии — внутри
	ToolsDir    string
	Python      string
	TempDir     string // снимки форков на время проверки; пусто — os.TempDir()
	Timeout     time.Duration
	MaxStdout   int
	MaxStderr   int
	MaxFile     int64 // файл снимка
	MaxSnapshot int64 // все файлы снимка
	Log         logkit.Logger
}

const (
	defaultToolsDir    = "/opt/layer-tools"
	defaultPython      = "/usr/bin/python3"
	defaultTimeout     = 30 * time.Second // типичный check — четверть секунды
	defaultMaxStdout   = 8 << 20
	defaultMaxStderr   = 64 << 10
	defaultMaxFile     = 4 << 20
	defaultMaxSnapshot = 32 << 20
	// waitDelay — после выхода утилиты или таймаута: потомок, который держит трубы вывода, не задерживает возврат дольше.
	waitDelay = 2 * time.Second
)

// utilityEnv — окружение утилиты целиком: переменные сервиса ей не нужны. HOME нужен ей при импорте, на запись — нет.
var utilityEnv = []string{"HOME=/tmp", "LANG=C.UTF-8", "XPM_NOVENV=1", "CONTEXT_NOVENV=1"}

// slugPattern — slug папки карты, как его пишет утилита: аргумент не начнётся с «-».
var slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// maxSlugLen — длина slug карты, которую принимают база и API: папка длиннее — не карта.
const maxSlugLen = 100

func validSlug(slug string) bool { return len(slug) <= maxSlugLen && slugPattern.MatchString(slug) }

var severities = map[string]bool{"error": true, "warning": true, "info": true}

// Finding — находка check --json утилиты: адрес элемента, правило, тяжесть и текст.
type Finding struct {
	Map      string  `json:"map"`
	Code     string  `json:"code"`
	Severity string  `json:"severity"`
	Message  string  `json:"message"`
	Node     *string `json:"node"`
	Link     *string `json:"link"`
	Ref      *string `json:"ref"`
	Field    *string `json:"field"`
	File     string  `json:"file"`
	Item     *string `json:"item"`
}

// Tool — утилита слоя образа и папка проектов, внутри которой она читает форки.
type Tool struct {
	cfg      Config
	projects string
	manifest Manifest
	syncDir  func(*os.File) error
	rulesMu  sync.Mutex
	rules    []Rule
}

// New — утилита по manifest.json своей копии; папка проектов — абсолютный путь, ссылки в нём раскрыты.
func New(cfg Config) (*Tool, error) {
	if !filepath.IsAbs(cfg.ProjectsDir) {
		return nil, fmt.Errorf("layertool: projects directory %q is not an absolute path", cfg.ProjectsDir)
	}
	projects, err := filepath.EvalSymlinks(cfg.ProjectsDir)
	if err != nil {
		return nil, fmt.Errorf("layertool: projects directory: %w", err)
	}
	if filepath.Dir(projects) == projects {
		return nil, fmt.Errorf("layertool: projects directory %q is the file system root", cfg.ProjectsDir)
	}
	cfg.ToolsDir = cmp.Or(cfg.ToolsDir, defaultToolsDir)
	cfg.Python = cmp.Or(cfg.Python, defaultPython)
	cfg.TempDir = cmp.Or(cfg.TempDir, os.TempDir())
	cfg.Timeout = cmp.Or(cfg.Timeout, defaultTimeout)
	cfg.MaxStdout = cmp.Or(cfg.MaxStdout, defaultMaxStdout)
	cfg.MaxStderr = cmp.Or(cfg.MaxStderr, defaultMaxStderr)
	cfg.MaxFile = cmp.Or(cfg.MaxFile, defaultMaxFile)
	cfg.MaxSnapshot = cmp.Or(cfg.MaxSnapshot, defaultMaxSnapshot)
	cfg.Log = cmp.Or(cfg.Log, logkit.Nop())
	if !filepath.IsAbs(cfg.TempDir) {
		return nil, fmt.Errorf("layertool: temp directory %q is not an absolute path", cfg.TempDir)
	}
	if cfg.Timeout <= 0 || cfg.MaxStdout <= 0 || cfg.MaxStderr <= 0 || cfg.MaxFile <= 0 || cfg.MaxSnapshot <= 0 {
		return nil, fmt.Errorf("layertool: timeout and limits must be positive: %v, %d, %d, %d, %d",
			cfg.Timeout, cfg.MaxStdout, cfg.MaxStderr, cfg.MaxFile, cfg.MaxSnapshot)
	}
	manifest, err := readManifest(cfg.ToolsDir)
	if err != nil {
		return nil, err
	}
	return &Tool{cfg: cfg, projects: projects, manifest: manifest, syncDir: (*os.File).Sync}, nil
}

// Tag — тег шаблона стратегии, из которого утилита образа.
func (t *Tool) Tag() string { return t.manifest.Tag }

// Config — конфигурация с подставленными значениями образа.
func (t *Tool) Config() Config { return t.cfg }

// Check — check --json утилиты по карте docs/xpm/<slug>/map.yaml форка, после сверки схем форка (VerifyFork), и файлы
// names форка того же чтения, что снимок утилиты: вернулось ровно то, что она проверила. Код 1 утилиты — находки вместе
// с ErrLayerCheckFailed, без файлов.
func (t *Tool) Check(ctx context.Context, fork, slug string, names []string) ([]Finding, []File, error) {
	if !validSlug(slug) {
		return nil, nil, fmt.Errorf("%w: %q", ErrInvalidSlug, slug)
	}
	r, err := t.openFork(fork)
	if err != nil {
		return nil, nil, err
	}
	findings, files, err := t.check(ctx, r, slug, names, nil)
	return findings, files, errors.Join(err, r.Close())
}

// CheckEdit — check --json утилиты по карте slug форка, в снимке которой файлы папки карты edited — свои, а не форка:
// так проверяется правка из базы, которой на диске ещё нет. Код 1 утилиты — находки вместе с ErrLayerCheckFailed.
func (t *Tool) CheckEdit(ctx context.Context, fork, slug string, edited []File) ([]Finding, error) {
	if !validSlug(slug) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidSlug, slug)
	}
	folder := path.Join("docs/xpm", slug)
	for _, f := range edited {
		if f.Absent || path.Clean(f.Name) != f.Name || path.Dir(f.Name) != folder {
			return nil, fmt.Errorf("layertool: %s: not a file of the map folder %s", f.Name, folder)
		}
	}
	r, err := t.openFork(fork)
	if err != nil {
		return nil, err
	}
	findings, _, err := t.check(ctx, r, slug, nil, edited)
	return findings, errors.Join(err, r.Close())
}

// check — утилита на снимке: она идёт по ссылкам и читает файлы рядом с картой, а в снимке — только обычные файлы
// форка, которые никто не подменит, пока она работает, и файлы edited вместо них.
func (t *Tool) check(ctx context.Context, r *os.Root, slug string, names []string, edited []File) ([]Finding, []File, error) {
	if err := t.verify(ctx, r); err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp(t.cfg.TempDir, "layertool-")
	if err != nil {
		return nil, nil, fmt.Errorf("layertool: snapshot: %w", err)
	}
	findings, files, err := t.run(ctx, r, dir, slug, names, edited)
	return findings, files, errors.Join(err, os.RemoveAll(dir))
}

func (t *Tool) run(ctx context.Context, r *os.Root, dir, slug string, names []string, edited []File) ([]Finding, []File, error) {
	s := &snapshot{fork: r, dir: dir, maxFile: t.cfg.MaxFile, room: t.cfg.MaxSnapshot, read: map[string][]byte{}}
	if err := s.take(slug); err != nil {
		return nil, nil, err
	}
	files, err := s.files(names)
	if err != nil {
		return nil, nil, err
	}
	if err := s.replace(edited); err != nil {
		return nil, nil, err
	}
	// Карта — из форка или своя в edited: новой карты в форке ещё нет, её файлы пишет запись после проверки.
	if _, err := os.Lstat(filepath.Join(s.dir, "docs", "xpm", slug, "map.yaml")); err != nil {
		return nil, nil, fmt.Errorf("layertool: docs/xpm/%s/map.yaml: %w", slug, fs.ErrNotExist)
	}
	ctx, cancel := context.WithTimeout(ctx, t.cfg.Timeout)
	defer cancel()
	script := filepath.Join(t.cfg.ToolsDir, "xpm-deep-dive", "scripts", "xpm.py")
	mapFile := filepath.Join(dir, "docs", "xpm", slug, "map.yaml")
	stdout, stderr := &capped{limit: t.cfg.MaxStdout}, &capped{limit: t.cfg.MaxStderr}
	cmd := exec.CommandContext(ctx, t.cfg.Python, "-I", "-B", script, "check", "--json", "--repo", dir, mapFile) //nolint:gosec // G204: Python и скрипт — из конфигурации образа, снимок — своя временная папка, slug — по образцу; shell нет
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = dir, utilityEnv, stdout, stderr, waitDelay
	runErr := cmd.Run()
	switch {
	case stdout.over || stderr.over:
		return nil, nil, fmt.Errorf("%w: output over the limit", ErrLayerUtilityFailed)
	case ctx.Err() != nil:
		return nil, nil, fmt.Errorf("%w: %w", ErrLayerUtilityFailed, ctx.Err())
	}
	code := 0
	if runErr != nil {
		var exit *exec.ExitError
		if !errors.As(runErr, &exit) {
			return nil, nil, fmt.Errorf("%w: %w", ErrLayerUtilityFailed, runErr)
		}
		code = exit.ExitCode()
	}
	if code != 0 && code != 1 {
		return nil, nil, fmt.Errorf("%w: exit %d: %s", ErrLayerUtilityFailed, code, reason(stderr.buf.String()))
	}
	findings, err := parseFindings(stdout.buf.Bytes(), slug)
	if err != nil {
		return nil, nil, err
	}
	if code == 1 {
		return findings, nil, fmt.Errorf("%w: %s", ErrLayerCheckFailed, slug)
	}
	return findings, files, nil
}

// maxReason — сколько байт причины сбоя утилиты идёт в ошибку и лог.
const maxReason = 300

// quoted — значение в кавычках в строке вывода утилиты: так значения карты пишут jsonschema и Python.
var quoted = regexp.MustCompile(`'[^'\n]*'|"[^"\n]*"`)

// reason — последняя непустая строка stderr утилиты (у трассировки Python — само исключение) без значений в кавычках —
// это значения карты, а причина уходит в лог, — не длиннее maxReason байт.
func reason(stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	last := quoted.ReplaceAllString(lines[len(lines)-1], "'…'")
	if len(last) > maxReason {
		last = strings.ToValidUTF8(last[:maxReason], "")
	}
	return last
}

// parseFindings — строго: один список находок этой карты без лишних полей, с правилом, текстом и файлом, тяжесть — из
// трёх. Регистр ключей encoding/json не различает: ключи пишет утилита образа, значения проверяются здесь.
func parseFindings(out []byte, slug string) ([]Finding, error) {
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.DisallowUnknownFields()
	var findings []Finding
	if err := dec.Decode(&findings); err != nil {
		return nil, fmt.Errorf("%w: output: %w", ErrLayerUtilityFailed, err)
	}
	if _, err := dec.Token(); findings == nil || !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: output is not one list of findings", ErrLayerUtilityFailed)
	}
	for _, f := range findings {
		if f.Map != slug || f.Code == "" || f.Message == "" || f.File == "" || !severities[f.Severity] {
			return nil, fmt.Errorf("%w: finding %q of map %q, severity %q: not of map %s, unknown severity or "+
				"no code, message or file", ErrLayerUtilityFailed, f.Code, f.Map, f.Severity, slug)
		}
	}
	return findings, nil
}

// Fork — путь к форку без ссылок внутри папки проектов. Граница — сначала по строке (openFork), ссылки раскрываются,
// только когда корень папки проектов принял путь: ни одна не ведёт наружу.
func (t *Tool) Fork(path string) (string, error) {
	r, err := t.openFork(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err = errors.Join(err, r.Close()); err != nil {
		return "", forkPathErr(path, err)
	}
	if _, ok := t.relative(resolved); !ok {
		return "", fmt.Errorf("%w: %s", ErrOutsideProjects, path)
	}
	return resolved, nil
}

// openFork — корень форка через корень папки проектов. Путь вне папки проектов отказ получает по строке, без обращения к
// ФС: что лежит вне папки, ответ не выдаёт. Ссылку наружу, в том числе подменённую после проверки, os.Root не пустит.
func (t *Tool) openFork(fork string) (*os.Root, error) {
	rel, ok := t.relative(fork)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrOutsideProjects, fork)
	}
	projects, err := os.OpenRoot(t.projects)
	var r *os.Root
	if err == nil {
		r, err = projects.OpenRoot(rel)
		err = errors.Join(err, projects.Close())
	}
	if err != nil {
		return nil, forkPathErr(fork, err)
	}
	return r, nil
}

// relative — путь от папки проектов: fork строго внутри неё, как её задали или с раскрытыми ссылками.
func (t *Tool) relative(fork string) (string, bool) {
	for _, root := range []string{filepath.Clean(t.cfg.ProjectsDir), t.projects} {
		if rel, ok := strings.CutPrefix(fork, root+string(filepath.Separator)); ok {
			return rel, true
		}
	}
	return "", false
}

// forkPathErr — форк не открылся: нет прав — как есть; нет пути, не папка, петля ссылок или ссылка наружу — форка нет.
func forkPathErr(fork string, err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("layertool: fork %s: %w", fork, err)
	}
	return fmt.Errorf("layertool: fork %s: %w: %w", fork, fs.ErrNotExist, err)
}

// forkFileErr — путь в форке не открылся: нет файла и нет прав — как есть; не папка, петля ссылок, ссылка наружу из
// корня форка и прочее — файл форка негоден.
func forkFileErr(name string, err error) error {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("layertool: %w", err)
	}
	return fmt.Errorf("%w: %s: %w", ErrForkFile, name, err)
}

// readDir — записи папки форка по имени. O_DIRECTORY и O_NONBLOCK: FIFO или файл на месте папки открытие не держит.
func readDir(r *os.Root, name string) ([]fs.DirEntry, error) {
	f, err := r.OpenFile(name, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, forkFileErr(name, err)
	}
	entries, err := f.ReadDir(-1)
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, errors.Join(err, f.Close())
}

// snapshot — копия файлов форка, которые читает check: папка карты, map.yaml соседних карт (пара и вложенные карты) и
// подготовка; room — сколько байт снимку ещё можно.
type snapshot struct {
	fork          *os.Root
	dir           string
	maxFile, room int64
	read          map[string][]byte // файлы снимка по пути от корня форка — те самые байты, что видит утилита
}

func (s *snapshot) take(slug string) error {
	entries, err := readDir(s.fork, "docs/xpm")
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := path.Join("docs/xpm", e.Name())
		switch {
		case e.Type()&fs.ModeSymlink != 0:
			err = fmt.Errorf("%w: %s is a link", ErrForkFile, name)
		case !e.IsDir():
		case e.Name() == slug:
			err = s.folder(name)
		default:
			err = s.copyIfExists(path.Join(name, "map.yaml"))
		}
		if err != nil {
			return err
		}
	}
	return s.copyIfExists(path.Join(".claude/skills/entrypoint/state/xpm", slug, "prep.yaml"))
}

// folder — файлы папки карты: карта, map.md и файлы общего контекста; вложенные папки check не читает.
func (s *snapshot) folder(name string) error {
	entries, err := readDir(s.fork, name)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() {
			if err := s.copy(path.Join(name, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// files — файлы names из снимка; чего в нём нет, снимок дочитывает к себе. Файла нет — Absent.
func (s *snapshot) files(names []string) ([]File, error) {
	out := make([]File, 0, len(names))
	for _, name := range names {
		if _, ok := s.read[name]; !ok {
			if err := s.copyIfExists(name); err != nil {
				return nil, err
			}
		}
		data, ok := s.read[name]
		out = append(out, File{Name: name, Data: data, Absent: !ok})
	}
	return out, nil
}

// replace — файлы edited в снимке вместо файлов форка: папку карты снимок уже завёл; файла с Absent в снимке нет.
func (s *snapshot) replace(edited []File) error {
	for _, f := range edited {
		name := filepath.Join(s.dir, filepath.FromSlash(f.Name))
		var err error
		if f.Absent {
			if err = os.Remove(name); errors.Is(err, fs.ErrNotExist) {
				err = nil
			}
		} else {
			err = errors.Join(os.MkdirAll(filepath.Dir(name), 0o700), os.WriteFile(name, f.Data, 0o600))
		}
		if err != nil {
			return fmt.Errorf("layertool: snapshot: %w", err)
		}
	}
	return nil
}

func (s *snapshot) copyIfExists(name string) error {
	if _, err := s.fork.Lstat(name); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return s.copy(name)
}

func (s *snapshot) copy(name string) error {
	data, err := readRegular(s.fork, name, min(s.maxFile, s.room))
	if err == nil {
		s.room -= int64(len(data))
		s.read[name] = data
		dst := filepath.Join(s.dir, filepath.FromSlash(name))
		err = errors.Join(os.MkdirAll(filepath.Dir(dst), 0o700), os.WriteFile(dst, data, 0o600))
	}
	return err
}

// readRegular — обычный файл форка не больше limit байт. Ссылку и не файл не открывает, файл, подменённый между Lstat и
// открытием, не принимает; O_NONBLOCK — FIFO, подставленный в этот миг, не держит открытие.
func readRegular(r *os.Root, name string, limit int64) ([]byte, error) {
	data, _, err := readStat(r, name, limit)
	return data, err
}

// readStat — readRegular и сведения об открытом файле: время изменения — того же чтения, что и содержимое.
func readStat(r *os.Root, name string, limit int64) ([]byte, fs.FileInfo, error) {
	before, err := r.Lstat(name)
	if err != nil {
		return nil, nil, forkFileErr(name, err)
	}
	if !before.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%w: %s is a link or not a regular file", ErrForkFile, name)
	}
	f, err := r.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, forkFileErr(name, err)
	}
	after, statErr := f.Stat()
	data, readErr := io.ReadAll(io.LimitReader(f, limit+1))
	ioErr := errors.Join(statErr, readErr, f.Close())
	if ioErr != nil || !os.SameFile(before, after) || int64(len(data)) > limit {
		return nil, nil, errors.Join(fmt.Errorf("%w: %s is over %d bytes or changed while read", ErrForkFile, name, limit), ioErr)
	}
	return data, after, nil
}

// capped — вывод до предела: лишнее читается и отбрасывается, чтобы потомок не встал на полной трубе. Буфер — полем, а
// не встроенным: io.Copy взял бы его ReadFrom мимо предела.
type capped struct {
	buf   bytes.Buffer
	limit int
	over  bool
}

func (c *capped) Write(p []byte) (int, error) {
	n := len(p)
	if room := c.limit - c.buf.Len(); n > room {
		c.over = true
		p = p[:room]
	}
	c.buf.Write(p)
	return n, nil
}
