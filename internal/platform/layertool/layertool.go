// Package layertool — утилита слоя КПО из образа (копия layer-tools/, в образе /opt/layer-tools): проверка карты форка
// стратегии подпроцессом без shell и сверка формата схем форка с тем, что знает утилита.
package layertool

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Config — папка проектов и утилита; нули — значения образа.
type Config struct {
	ProjectsDir string // абсолютный путь: форки стратегии — внутри
	ToolsDir    string
	Python      string
	Timeout     time.Duration
	MaxStdout   int
	MaxStderr   int
}

const (
	defaultToolsDir  = "/opt/layer-tools"
	defaultPython    = "/usr/bin/python3"
	defaultTimeout   = 30 * time.Second // типичный check — четверть секунды
	defaultMaxStdout = 8 << 20
	defaultMaxStderr = 64 << 10
	// waitDelay — после таймаута: потомок, который держит трубы вывода, не задерживает возврат дольше.
	waitDelay = 2 * time.Second
)

// utilityEnv — окружение утилиты целиком: она идёт по ссылкам внутри форка, и ссылка на /proc/self/environ вынесла бы
// секреты сервиса в текст находки. HOME нужен ей при импорте, на запись — нет.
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
	cfg.ToolsDir = cmp.Or(cfg.ToolsDir, defaultToolsDir)
	cfg.Python = cmp.Or(cfg.Python, defaultPython)
	cfg.Timeout = cmp.Or(cfg.Timeout, defaultTimeout)
	cfg.MaxStdout = cmp.Or(cfg.MaxStdout, defaultMaxStdout)
	cfg.MaxStderr = cmp.Or(cfg.MaxStderr, defaultMaxStderr)
	manifest, err := readManifest(cfg.ToolsDir)
	if err != nil {
		return nil, err
	}
	return &Tool{cfg: cfg, projects: projects, manifest: manifest}, nil
}

// Tag — тег шаблона стратегии, из которого утилита образа.
func (t *Tool) Tag() string { return t.manifest.Tag }

// Check — check --json утилиты по карте docs/xpm/<slug>/map.yaml форка. Код 1 утилиты — находки вместе с
// ErrLayerCheckFailed.
func (t *Tool) Check(ctx context.Context, fork, slug string) ([]Finding, error) {
	if !slugPattern.MatchString(slug) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidSlug, slug)
	}
	root, err := inside(t.projects, fork)
	if err != nil {
		return nil, err
	}
	mapFile, err := inside(root, filepath.Join(root, "docs", "xpm", slug, "map.yaml"))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, t.cfg.Timeout)
	defer cancel()
	script := filepath.Join(t.cfg.ToolsDir, "xpm-deep-dive", "scripts", "xpm.py")
	stdout, stderr := &capped{limit: t.cfg.MaxStdout}, &capped{limit: t.cfg.MaxStderr}
	cmd := exec.CommandContext(ctx, t.cfg.Python, "-I", "-B", script, "check", "--json", "--repo", root, mapFile) //nolint:gosec // G204: Python и скрипт — из конфигурации образа, форк и карта — внутри папки проектов без ссылок наружу, slug — по образцу; shell нет
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = root, utilityEnv, stdout, stderr, waitDelay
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
	findings, err := parseFindings(stdout.buf.Bytes())
	if err != nil {
		return nil, err
	}
	if code == 1 {
		return findings, fmt.Errorf("%w: %s", ErrLayerCheckFailed, slug)
	}
	return findings, nil
}

// parseFindings — строго: один список находок без лишних полей, тяжесть — из трёх.
func parseFindings(out []byte) ([]Finding, error) {
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.DisallowUnknownFields()
	var findings []Finding
	if err := dec.Decode(&findings); err != nil {
		return nil, fmt.Errorf("%w: output: %w", ErrLayerUtilityFailed, err)
	}
	if findings == nil || dec.More() {
		return nil, fmt.Errorf("%w: output is not one list of findings", ErrLayerUtilityFailed)
	}
	for _, f := range findings {
		if !severities[f.Severity] {
			return nil, fmt.Errorf("%w: finding %s: severity %q", ErrLayerUtilityFailed, f.Code, f.Severity)
		}
	}
	return findings, nil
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
