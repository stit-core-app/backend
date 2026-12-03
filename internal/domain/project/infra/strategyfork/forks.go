package strategyfork

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

// BuiltinConfig — встроенные проекты: папка данных приложения и опись в образе; пустая опись — значение образа.
type BuiltinConfig struct {
	AppDataDir string // абсолютный путь; пусто — встроенного проекта нет
	Dir        string
}

const defaultBuiltinDir = "/opt/builtin"

// kebab — организация и адрес карты описи: строчные латинские буквы и цифры через дефис, как у форка и утилиты.
var kebab = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// manifest — manifest.json описи: встроенные проекты по порядку перечня проектов.
type manifest struct {
	Projects []manifestProject `json:"projects"`
}

// manifestProject — встроенный проект описи: организация, имя, описание и карты по порядку перечня.
type manifestProject struct {
	Org         string        `json:"org"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Maps        []manifestMap `json:"maps"`
}

// manifestMap — карта описи; source — откуда её файлы (репо, тег или коммит и путь) для того, кто обновляет опись.

type manifestMap struct {
	Slug    string `json:"slug"`
	Access  string `json:"access"`
	Default bool   `json:"default"`
	Source  string `json:"source"`
}

// Forks — форки папки проектов и папки встроенных проектов в папке данных приложения: путь выбирает, чья утилита его
// читает и пишет. Подключают только форки папки проектов.
type Forks struct {
	projects    *Fork
	builtin     *Fork // nil — папок встроенных проектов нет: папку данных не задали или папку не создать (unavailable)
	unavailable error
	catalog     project.BuiltinCatalog
	images      map[string][]project.MapFile // файлы карт описи по «<организация>/<адрес>» и путям в папке проекта
}

// NewForks — форки projects и встроенные проекты описи cfg.Dir в папках cfg.AppDataDir/projects/<организация>. Без
// папки данных встроенных проектов нет, проекта без карт — тоже; папку не создать — Place отвечает причиной. Опись не
// читается или не по форме, путь папки данных не абсолютный — ошибка старта.
func NewForks(projects *Fork, cfg BuiltinConfig, tools layertool.Config) (*Forks, error) {
	f := &Forks{projects: projects, unavailable: errors.New("APP_DATA_DIR is not set or the manifest has no maps")}
	if cfg.AppDataDir == "" {
		return f, nil
	}
	if !filepath.IsAbs(cfg.AppDataDir) {
		return nil, fmt.Errorf("builtin project: APP_DATA_DIR %q is not an absolute path", cfg.AppDataDir)
	}
	dir := cmp.Or(cfg.Dir, defaultBuiltinDir)
	m, err := readManifest(dir)
	if err != nil {
		return nil, err
	}
	projectsDir := filepath.Join(filepath.Clean(cfg.AppDataDir), "projects")
	f.images = map[string][]project.MapFile{}
	for _, mp := range m.Projects {
		bp := project.BuiltinProject{Org: mp.Org, Name: mp.Name, Description: mp.Description, Root: filepath.Join(projectsDir, mp.Org)}
		for _, mm := range mp.Maps {
			bp.Maps = append(bp.Maps, project.BuiltinMap{Slug: mm.Slug, Access: project.Access(mm.Access), Default: mm.Default})
			if f.images[mp.Org+"/"+mm.Slug], err = readImage(dir, mp.Org, mm.Slug); err != nil {
				return nil, err
			}
		}
		if len(bp.Maps) > 0 {
			f.catalog.Projects = append(f.catalog.Projects, bp)
		}
	}
	if len(f.catalog.Projects) == 0 {
		return f, nil
	}
	f.unavailable = nil
	for _, bp := range f.catalog.Projects {
		f.unavailable = cmp.Or(f.unavailable, os.MkdirAll(bp.Root, 0o750))
	}
	if f.unavailable == nil {
		tools.ProjectsDir = projectsDir
		tool, err := layertool.New(tools)
		if err != nil {
			return nil, fmt.Errorf("builtin project: %w", err)
		}
		f.builtin = &Fork{tool: tool}
	}
	return f, nil
}

// readManifest — опись dir: организации и адреса — kebab-case, имя не пустое, организации и адреса в проекте не
// повторяются, доступ — editable или read-only, карта по умолчанию — не больше одной на всю опись.
func readManifest(dir string) (manifest, error) {
	data, err := fs.ReadFile(os.DirFS(dir), "manifest.json")
	if err != nil {
		return manifest{}, fmt.Errorf("builtin project: manifest in %s: %w", dir, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var m manifest
	if err := dec.Decode(&m); err != nil {
		return manifest{}, fmt.Errorf("builtin project: manifest in %s: %w", dir, err)
	}
	orgs, defaults := []string{}, 0
	for _, mp := range m.Projects {
		if !kebab.MatchString(mp.Org) || slices.Contains(orgs, mp.Org) || mp.Name == "" {
			return manifest{}, fmt.Errorf("builtin project: manifest in %s: project %q: organization not kebab-case or repeated, or no name", dir, mp.Org)
		}
		orgs = append(orgs, mp.Org)
		if err := new(project.Project).Describe(mp.Description); err != nil {
			return manifest{}, fmt.Errorf("builtin project: manifest in %s: project %q: %w", dir, mp.Org, err)
		}
		slugs := []string{}
		for _, mm := range mp.Maps {
			known := mm.Access == string(project.AccessEditable) || mm.Access == string(project.AccessReadOnly)
			if !kebab.MatchString(mm.Slug) || slices.Contains(slugs, mm.Slug) || !known {
				return manifest{}, fmt.Errorf("builtin project: manifest in %s: map %q: slug not kebab-case or repeated, or access unknown", dir, mm.Slug)
			}
			slugs = append(slugs, mm.Slug)
			if mm.Default {
				defaults++
			}
		}
	}
	if defaults > 1 {
		return manifest{}, fmt.Errorf("builtin project: manifest in %s: several default maps", dir)
	}
	return m, nil
}

// readImage — файлы карты slug проекта org описи dir по путям в папке проекта: файл слоя map.yaml, его читаемый вид
// map.md, файл находок map.findings.yaml и подготовка prep.yaml в ветке state — три последних, если они есть.
func readImage(dir, org, slug string) ([]project.MapFile, error) {
	targets := []struct{ file, name string }{
		{"map.yaml", "docs/xpm/" + slug + "/map.yaml"},
		{"map.md", "docs/xpm/" + slug + "/map.md"},
		{"map.findings.yaml", "docs/xpm/" + slug + "/map.findings.yaml"},
		{"prep.yaml", ".claude/skills/entrypoint/state/xpm/" + slug + "/prep.yaml"},
	}
	files := []project.MapFile{}
	for i, x := range targets {
		data, err := fs.ReadFile(os.DirFS(dir), path.Join("maps", org, slug, x.file))
		switch {
		case errors.Is(err, fs.ErrNotExist) && i > 0:
			continue
		case err != nil:
			return nil, fmt.Errorf("builtin project: map %s/%s: %w", org, slug, err)
		}
		files = append(files, project.MapFile{Name: x.name, Data: data})
	}
	return files, nil
}

// Catalog — опись встроенных проектов; пусто — их нет на этом устройстве.
func (f *Forks) Catalog() project.BuiltinCatalog { return f.catalog }

// Image — файлы карты slug описи организации org из образа по путям в папке проекта; nil — карты нет в описи.
func (f *Forks) Image(org, slug string) []project.MapFile {
	return slices.Clone(f.images[org+"/"+slug])
}

// Place кладёт в папку встроенного проекта организации org схемы слоя образа и файлы карт slugs из описи, у которых на
// диске нет файла слоя: временным файлом и переименованием, папки — по пути. Файл, сохранённый мимо приложения, пока шла
// запись, — ErrFilesChanged, ничего не переименовано.
func (f *Forks) Place(ctx context.Context, org string, slugs []string) error {
	if f.builtin == nil {
		return fmt.Errorf("%w: folder of the built-in project: %w", project.ErrStrategyUnavailable, f.unavailable)
	}
	at := slices.IndexFunc(f.catalog.Projects, func(p project.BuiltinProject) bool { return p.Org == org })
	if at < 0 {
		return fmt.Errorf("builtin project: organization %q is not in the manifest", org)
	}
	schemas, err := f.builtin.tool.Schemas()
	if err != nil {
		return fmt.Errorf("builtin project: %w", err)
	}
	files := mapFiles(schemas)
	for _, slug := range slugs {
		files = append(files, f.images[org+"/"+slug]...)
	}
	names := make([]string, len(files))
	for i, file := range files {
		names[i] = file.Name
	}
	root := f.catalog.Projects[at].Root
	disk, err := f.builtin.tool.Files(root, names)
	if err != nil {
		return forkErr(err)
	}
	place := slices.Clone(files[:len(schemas)])
	for _, slug := range slugs {
		layer := "docs/xpm/" + slug + "/map.yaml"
		if i := slices.IndexFunc(disk, func(d layertool.File) bool { return d.Name == layer }); i >= 0 && disk[i].Absent {
			place = append(place, f.images[org+"/"+slug]...)
		}
	}
	dirs := []string{}
	for _, file := range place {
		if dir := path.Dir(file.Name); !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	if err := f.builtin.tool.MakeDirs(root, dirs); err != nil {
		return forkErr(err)
	}
	return f.builtin.Write(ctx, root, place, project.Fingerprints(mapFiles(disk)))
}

// fork — чей путь strategy: папки встроенного проекта или папки проектов.
func (f *Forks) fork(strategy string) *Fork {
	if f.builtin != nil && f.builtin.tool.Contains(strategy) {
		return f.builtin
	}
	return f.projects
}

func (f *Forks) Inspect(ctx context.Context, path string) (string, error) {
	return f.projects.Inspect(ctx, path)
}

func (f *Forks) Maps(ctx context.Context, strategy string) ([]string, error) {
	return f.fork(strategy).Maps(ctx, strategy)
}

func (f *Forks) ReadMap(ctx context.Context, strategy, slug string) ([]project.MapFile, error) {
	return f.fork(strategy).ReadMap(ctx, strategy, slug)
}

func (f *Forks) ReadFolder(ctx context.Context, strategy, slug string) ([]project.FolderFile, error) {
	return f.fork(strategy).ReadFolder(ctx, strategy, slug)
}

func (f *Forks) Check(ctx context.Context, strategy, slug string) ([]project.Finding, []project.MapFile, error) {
	return f.fork(strategy).Check(ctx, strategy, slug)
}

func (f *Forks) CheckEdit(ctx context.Context, strategy, slug string, edited []project.MapFile) ([]project.Finding, error) {
	return f.fork(strategy).CheckEdit(ctx, strategy, slug, edited)
}

func (f *Forks) MergeFindings(ctx context.Context, strategy, slug string, source, findings, run []byte) (*project.MergedFindings, error) {
	return f.fork(strategy).MergeFindings(ctx, strategy, slug, source, findings, run)
}

func (f *Forks) Rules(ctx context.Context, strategy string) ([]project.Rule, error) {
	return f.fork(strategy).Rules(ctx, strategy)
}

func (f *Forks) Build(ctx context.Context, strategy, slug string, source []byte) ([]byte, error) {
	return f.fork(strategy).Build(ctx, strategy, slug, source)
}

func (f *Forks) Write(ctx context.Context, strategy string, files []project.MapFile, seen []project.Fingerprint) error {
	return f.fork(strategy).Write(ctx, strategy, files, seen)
}

func (f *Forks) WriteAccess(ctx context.Context, strategy, slug string) project.FilesWrite {
	return f.fork(strategy).WriteAccess(ctx, strategy, slug)
}

func (f *Forks) Sweep(ctx context.Context, strategy string, files []string, before time.Time) error {
	return f.fork(strategy).Sweep(ctx, strategy, files, before)
}
