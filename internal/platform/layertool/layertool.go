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
	"strings"
	"syscall"
	"time"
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
	return &Tool{cfg: cfg, projects: projects, manifest: manifest}, nil
}

// Tag — тег шаблона стратегии, из которого утилита образа.
func (t *Tool) Tag() string { return t.manifest.Tag }

// Config — конфигурация с подставленными значениями образа.
func (t *Tool) Config() Config { return t.cfg }

// Check — check --json утилиты по карте docs/xpm/<slug>/map.yaml форка, после сверки схем форка (VerifyFork). Код 1
// утилиты — находки вместе с ErrLayerCheckFailed.
func (t *Tool) Check(ctx context.Context, fork, slug string) ([]Finding, error) {
	if !slugPattern.MatchString(slug) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidSlug, slug)
	}
	r, err := t.openFork(fork)
	if err != nil {
		return nil, err
	}
	findings, err := t.check(ctx, r, slug)
	return findings, errors.Join(err, r.Close())
}

// check — утилита на снимке: она идёт по ссылкам и читает файлы рядом с картой, а в снимке — только обычные файлы
// форка, которые никто не подменит, пока она работает.
func (t *Tool) check(ctx context.Context, r *os.Root, slug string) ([]Finding, error) {
	if err := t.verify(ctx, r); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(t.cfg.TempDir, "layertool-")
	if err != nil {
		return nil, fmt.Errorf("layertool: snapshot: %w", err)
	}
	findings, err := t.run(ctx, r, dir, slug)
	return findings, errors.Join(err, os.RemoveAll(dir))
}

func (t *Tool) run(ctx context.Context, r *os.Root, dir, slug string) ([]Finding, error) {
	s := &snapshot{fork: r, dir: dir, maxFile: t.cfg.MaxFile, room: t.cfg.MaxSnapshot}
	if err := s.take(slug); err != nil {
		return nil, err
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
		return nil, fmt.Errorf("%w: output over the limit", ErrLayerUtilityFailed)
	case ctx.Err() != nil:
		return nil, fmt.Errorf("%w: %w", ErrLayerUtilityFailed, ctx.Err())
	}
	code := 0
	if runErr != nil {
		var exit *exec.ExitError
		if !errors.As(runErr, &exit) {
			return nil, fmt.Errorf("%w: %w", ErrLayerUtilityFailed, runErr)
		}
		code = exit.ExitCode()
	}
	if code != 0 && code != 1 {
		return nil, fmt.Errorf("%w: exit %d: %s", ErrLayerUtilityFailed, code, strings.TrimSpace(stderr.buf.String()))
	}
	findings, err := parseFindings(stdout.buf.Bytes(), slug)
	if err != nil {
		return nil, err
	}
	if code == 1 {
		return findings, fmt.Errorf("%w: %s", ErrLayerCheckFailed, slug)
	}
	return findings, nil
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

// openFork — корень форка через корень папки проектов: ссылку, подменённую после проверки пути, os.Root наружу не
// пустит.
func (t *Tool) openFork(fork string) (*os.Root, error) {
	root, err := inside(t.projects, fork)
	if err != nil {
		return nil, err
	}
	projects, err := os.OpenRoot(t.projects)
	var r *os.Root
	if err == nil {
		r, err = projects.OpenRoot(strings.TrimPrefix(root, t.projects+string(filepath.Separator)))
		err = errors.Join(err, projects.Close())
	}
	if err != nil {
		return nil, fmt.Errorf("layertool: fork: %w", err)
	}
	return r, nil
}

// inside — path без ссылок, строго внутри root: «..» и ссылка наружу из папки не выводят.
func inside(root, path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("layertool: %w", err)
	}
	if !strings.HasPrefix(resolved, strings.TrimSuffix(root, string(filepath.Separator))+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %s", ErrOutsideProjects, path)
	}
	return resolved, nil
}

// snapshot — копия файлов форка, которые читает check: папка карты, map.yaml соседних карт (пара и вложенные карты) и
// подготовка; room — сколько байт снимку ещё можно.
type snapshot struct {
	fork          *os.Root
	dir           string
	maxFile, room int64
}

func (s *snapshot) take(slug string) error {
	entries, err := fs.ReadDir(s.fork.FS(), "docs/xpm")
	if err != nil {
		return fmt.Errorf("layertool: %w", err)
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
	if _, err := os.Lstat(filepath.Join(s.dir, "docs", "xpm", slug, "map.yaml")); err != nil {
		return fmt.Errorf("layertool: docs/xpm/%s/map.yaml: %w", slug, fs.ErrNotExist)
	}
	return s.copyIfExists(path.Join(".claude/skills/entrypoint/state/xpm", slug, "prep.yaml"))
}

// folder — файлы папки карты: карта, map.md и файлы общего контекста; вложенные папки check не читает.
func (s *snapshot) folder(name string) error {
	entries, err := fs.ReadDir(s.fork.FS(), name)
	if err != nil {
		return fmt.Errorf("layertool: %w", err)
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
		dst := filepath.Join(s.dir, filepath.FromSlash(name))
		err = errors.Join(os.MkdirAll(filepath.Dir(dst), 0o700), os.WriteFile(dst, data, 0o600))
	}
	return err
}

// readRegular — обычный файл форка не больше limit байт. Ссылку и не файл не открывает, файл, подменённый между Lstat и
// открытием, не принимает; O_NONBLOCK — FIFO, подставленный в этот миг, не держит открытие.
func readRegular(r *os.Root, name string, limit int64) ([]byte, error) {
	before, err := r.Lstat(name)
	if err != nil {
		return nil, fmt.Errorf("layertool: %w", err)
	}
	if !before.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s is a link or not a regular file", ErrForkFile, name)
	}
	f, err := r.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("layertool: %w", err)
	}
	after, statErr := f.Stat()
	data, readErr := io.ReadAll(io.LimitReader(f, limit+1))
	ioErr := errors.Join(statErr, readErr, f.Close())
	if ioErr != nil || !os.SameFile(before, after) || int64(len(data)) > limit {
		return nil, errors.Join(fmt.Errorf("%w: %s is over %d bytes or changed while read", ErrForkFile, name, limit), ioErr)
	}
	return data, nil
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
