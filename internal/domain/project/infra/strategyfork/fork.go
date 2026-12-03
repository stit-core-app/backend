// Package strategyfork — форки стратегии в папке проектов через утилиту слоя образа: путь без ссылок и сверка формата
// схем форка (layertool.VerifyFork).
package strategyfork

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

// errNoProjects — папка проектов не задана.
var errNoProjects = fmt.Errorf("%w: PROJECTS_DIR is not set", project.ErrStrategyUnavailable)

type Fork struct {
	tool *layertool.Tool // nil — папка проектов не задана: подключить форк нельзя, сервис работает
}

// New — форки папки cfg.ProjectsDir; пустая — без папки проектов. Папка или утилита образа не годятся — ошибка
// старта.
func New(cfg layertool.Config) (*Fork, error) {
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
		return "", errNoProjects
	}
	resolved, err := f.tool.Fork(path)
	if err == nil {
		err = f.tool.VerifyFork(ctx, resolved)
	}
	if err == nil {
		return resolved, nil
	}
	// Папка без схем слоя — не форк: сверка отдаёт и «формат не тот», и «нет файла».
	if !errors.Is(err, fs.ErrNotExist) && (errors.Is(err, layertool.ErrFormatVersionMismatch) || errors.Is(err, layertool.ErrForkFile)) {
		return "", fmt.Errorf("%w: %w", project.ErrFormatVersionMismatch, err)
	}
	return "", forkErr(err)
}

func (f *Fork) Maps(_ context.Context, strategy string) ([]string, error) {
	if f.tool == nil {
		return nil, errNoProjects
	}
	slugs, err := f.tool.Maps(strategy)
	if err != nil {
		return nil, forkErr(err)
	}
	return slugs, nil
}

func (f *Fork) ReadMap(_ context.Context, strategy, slug string) ([]project.MapFile, error) {
	if f.tool == nil {
		return nil, errNoProjects
	}
	files, err := f.tool.Files(strategy, project.MapFiles(slug))
	if err != nil {
		return nil, forkErr(err)
	}
	return mapFiles(files), nil
}

// ReadFolder — файлы папки карты slug форка для показа по порядку FolderFiles: содержимое и время изменения того же
// чтения, файла нет или он не прочитан — без отказа всего чтения.
func (f *Fork) ReadFolder(_ context.Context, strategy, slug string) ([]project.FolderFile, error) {
	if f.tool == nil {
		return nil, errNoProjects
	}
	files, err := f.tool.Stamped(strategy, project.FolderFiles(slug))
	if err != nil {
		return nil, forkErr(err)
	}
	out := make([]project.FolderFile, len(files))
	for i, file := range files {
		out[i] = project.FolderFile{
			MapFile: project.MapFile{Name: file.Name, Data: file.Data, Absent: file.Absent}, ModTime: file.ModTime,
			Unreadable: file.Err != nil,
		}
	}
	return out, nil
}

// WriteAccess — пишет ли приложение в папку карты slug форка: папка только для чтения — закрыта; форка нет, он вне папки
// проектов или папку не открыть — недоступна, как у записи правки; папки карты нет — открыта, её отсутствие видит
// сверка. Отказ проверки перечень не роняет: папка, которую не проверить, — недоступна.
func (f *Fork) WriteAccess(_ context.Context, strategy, slug string) project.FilesWrite {
	if f.tool == nil {
		return project.FilesWriteUnavailable
	}
	switch err := f.tool.Writable(strategy, "docs/xpm/"+slug); {
	case err == nil:
		return project.FilesWriteOpen
	case errors.Is(err, layertool.ErrForkReadOnly):
		return project.FilesWriteClosed
	}
	return project.FilesWriteUnavailable
}

// Check — карта slug форка проверена утилитой слоя: находки и файлы карты по порядку MapFiles из того же чтения, что
// снимок утилиты; ошибки среди находок — ещё и ErrLayerCheckFailed.
func (f *Fork) Check(ctx context.Context, strategy, slug string) ([]project.Finding, []project.MapFile, error) {
	if f.tool == nil {
		return nil, nil, errNoProjects
	}
	found, files, err := f.tool.Check(ctx, strategy, slug, project.MapFiles(slug))
	out, err := checked(found, err)
	if err != nil {
		return out, nil, err
	}
	return out, mapFiles(files), nil
}

// CheckEdit — карта slug форка проверена утилитой слоя с файлами папки карты edited вместо файлов форка: находки;
// ошибки среди них — ещё и ErrLayerCheckFailed.
func (f *Fork) CheckEdit(ctx context.Context, strategy, slug string, edited []project.MapFile) ([]project.Finding, error) {
	if f.tool == nil {
		return nil, errNoProjects
	}
	found, err := f.tool.CheckEdit(ctx, strategy, slug, forkFiles(edited))
	return checked(found, err)
}

// Build — map.md карты slug, который собирает утилита слоя из файла карты source.
func (f *Fork) Build(ctx context.Context, strategy, slug string, source []byte) ([]byte, error) {
	if f.tool == nil {
		return nil, errNoProjects
	}
	md, err := f.tool.Build(ctx, strategy, slug, source)
	if _, err := checked(nil, err); err != nil {
		return nil, err
	}
	return md, nil
}

// MergeFindings — прогон аудита run слит с находками карты slug помощником общей проверки на снимке форка, где файл
// карты — source, а файл находок — findings (nil — его нет).
func (f *Fork) MergeFindings(ctx context.Context, strategy, slug string, source, findings, run []byte) (*project.MergedFindings, error) {
	if f.tool == nil {
		return nil, errNoProjects
	}
	m, err := f.tool.Merge(ctx, strategy, slug, source, findings, run)
	if errors.Is(err, layertool.ErrMergeRefused) {
		return nil, fmt.Errorf("%w: %w", project.ErrMergeRefused, err)
	}
	if _, err := checked(nil, err); err != nil {
		return nil, err
	}
	return &project.MergedFindings{
		File: m.File, Added: keys(m.Added), Updated: keys(m.Updated), Removed: keys(m.Removed), Report: keys(m.Report),
		Taken: keys(m.Taken), Neighbor: keys(m.Neighbor), Lost: keys(m.Lost),
	}, nil
}

// keys — ключи находок помощника в ключи домена.
func keys(in []layertool.Key) []project.FindingKey {
	out := make([]project.FindingKey, len(in))
	for i, k := range in {
		out[i] = project.FindingKey{Code: k.Code, Ref: k.Ref, Field: k.Field}
	}
	return out
}

// Write кладёт файлы в форк: каждый — временным файлом в той же папке и переименованием.
func (f *Fork) Write(ctx context.Context, strategy string, files []project.MapFile, seen []project.Fingerprint) error {
	if f.tool == nil {
		return errNoProjects
	}
	compared := make(map[string]string, len(seen))
	for _, s := range seen {
		compared[s.Name] = s.SHA256
	}
	if err := f.tool.Write(ctx, strategy, forkFiles(files), compared); err != nil {
		return forkErr(err)
	}
	return nil
}

// Sweep убирает временные файлы оборванной записи files форка, изменённые раньше before.
func (f *Fork) Sweep(_ context.Context, strategy string, files []string, before time.Time) error {
	if f.tool == nil {
		return errNoProjects
	}
	if err := f.tool.Sweep(strategy, files, before); err != nil {
		return forkErr(err)
	}
	return nil
}

// Rules — реестр правил утилиты слоя образа.
func (f *Fork) Rules(ctx context.Context, _ string) ([]project.Rule, error) {
	if f.tool == nil {
		return nil, errNoProjects
	}
	rules, err := f.tool.Rules(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", project.ErrLayerUtilityFailed, err)
	}
	out := make([]project.Rule, 0, len(rules))
	for _, r := range rules {
		out = append(out, project.Rule{Code: r.Code, Severity: r.Severity, Act: r.Act})
	}
	return out, nil
}

// deref — значение необязательного поля находки утилиты; его нет — пусто.
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// forkFiles — файлы карты домена в файлы форка.
func forkFiles(files []project.MapFile) []layertool.File {
	out := make([]layertool.File, len(files))
	for i, file := range files {
		out[i] = layertool.File{Name: file.Name, Data: file.Data, Absent: file.Absent}
	}
	return out
}

// checked — находки и отказ утилиты в типах домена: находки есть у проверки, которая прошла или нашла в карте ошибки.
func checked(found []layertool.Finding, err error) ([]project.Finding, error) {
	switch {
	case err == nil, errors.Is(err, layertool.ErrLayerCheckFailed):
	case errors.Is(err, layertool.ErrLayerUtilityFailed):
		return nil, fmt.Errorf("%w: %w", project.ErrLayerUtilityFailed, err)
	case errors.Is(err, layertool.ErrFormatVersionMismatch):
		return nil, fmt.Errorf("%w: %w", project.ErrFormatVersionMismatch, err)
	case errors.Is(err, layertool.ErrInvalidSlug):
		return nil, fmt.Errorf("%w: %w", project.ErrInvalidMapFolder, err)
	default:
		return nil, forkErr(err)
	}
	out := make([]project.Finding, 0, len(found))
	for _, x := range found {
		out = append(out, project.Finding{
			Code: x.Code, Severity: x.Severity, Message: x.Message, File: x.File, Ref: deref(x.Ref), Field: deref(x.Field),
		})
	}
	if err != nil {
		return out, fmt.Errorf("%w: %w", project.ErrLayerCheckFailed, err)
	}
	return out, nil
}

// mapFiles — файлы форка в файлы карты домена.
func mapFiles(files []layertool.File) []project.MapFile {
	out := make([]project.MapFile, len(files))
	for i, file := range files {
		out[i] = project.MapFile{Name: file.Name, Data: file.Data, Absent: file.Absent}
	}
	return out
}

// forkErr — отказ папки проектов: форк вне её или пропал, файл карты не читается, нет прав.
func forkErr(err error) error {
	switch {
	case errors.Is(err, layertool.ErrOutsideProjects):
		return fmt.Errorf("%w: %w", project.ErrOutsideProjects, err)
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%w: %w", project.ErrStrategyNotFound, err)
	case errors.Is(err, layertool.ErrForkFile):
		return fmt.Errorf("%w: %w", project.ErrUnreadableMapFile, err)
	case errors.Is(err, layertool.ErrFileChanged):
		return fmt.Errorf("%w: %w", project.ErrFilesChanged, err)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Errorf("%w: %w", project.ErrStrategyUnavailable, err)
	}
	return fmt.Errorf("strategy fork: %w", err)
}
