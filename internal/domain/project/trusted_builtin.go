package project

import (
	"context"
	"errors"
	"slices"
)

// EnsureBuiltinProjects — встроенные проекты из описи образа по её порядку: заведены, путь каждого — его папка в папке
// данных приложения, описание — из описи, файлы карт описи, которых нет в базе, лежат в ней (лежащие файлы не
// трогаются). Пусто — встроенных
// проектов на этом устройстве нет; организацию держит подключённый проект — ErrBuiltInProject.
func (t *Trusted) EnsureBuiltinProjects(ctx context.Context) ([]*Project, error) {
	out := []*Project{}
	for _, bp := range t.d.Builtin.Catalog().Projects {
		p, err := ensureBuiltin(ctx, t.d, bp)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// ensureBuiltin — встроенный проект bp описи: заведён, путь — его папка, описание — из описи, файлы карт, которых нет
// в базе, — в ней.
func ensureBuiltin(ctx context.Context, d TrustedDeps, bp BuiltinProject) (*Project, error) {
	p, err := d.Projects.GetByOrg(ctx, bp.Org)
	inBase := []*MapFolder{}
	switch {
	case errors.Is(err, ErrNotFound):
		p, err = NewBuiltinProject(bp.Org, bp.Name, bp.Root)
	case err == nil && p.Origin != OriginBuiltin:
		return nil, ErrBuiltInProject
	case err == nil:
		inBase, err = d.Folders.List(ctx, p.ID)
	}
	if err != nil {
		return nil, err
	}
	if err := d.Builtin.Place(ctx, bp.Org, bp.missing(inBase)); err != nil {
		return nil, err
	}
	switch {
	case p.ID == "":
		p.Description = bp.Description
		err = d.Projects.Insert(ctx, p)
	case p.Strategy != bp.Root || p.Description != bp.Description:
		p.Strategy, p.Description = bp.Root, bp.Description
		err = d.Projects.Update(ctx, p)
	}
	if err != nil {
		return nil, err
	}
	return p, nil
}

// RecordBuiltinMapFolder заводит папку карты slug встроенного проекта с доступом по описи и отмечает загрузку её
// файлов files отметкой stamp — в транзакции вызывающего. Проект не встроенный — ErrNotFound.
func (t *Trusted) RecordBuiltinMapFolder(
	ctx context.Context, projectID, slug string, files []Fingerprint, stamp LoadStamp,
) (*MapFolder, error) {
	p, err := t.d.Projects.GetByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if p.Origin != OriginBuiltin {
		return nil, ErrNotFound
	}
	bp, _ := t.d.Builtin.Catalog().project(p.Org)
	access, reason := bp.access(slug)
	var folder *MapFolder
	err = t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		_, err := syncFolder(txCtx, t.d.Folders, RecordMapFolderSyncInput{
			ProjectID: projectID, Slug: slug, Outcome: OutcomeNew, Access: access, Reason: reason,
		})
		if err == nil {
			folder, err = syncFolder(txCtx, t.d.Folders, RecordMapFolderSyncInput{
				ProjectID: projectID, Slug: slug, Outcome: OutcomeLoaded, Files: files, Stamp: stamp,
			})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return folder, nil
}

// DefaultMap — карта по умолчанию: встроенный проект и папка карты описи с отметкой «по умолчанию» в базе. nil — её
// нет: встроенных проектов нет на этом устройстве, в описи нет карты по умолчанию, её проект в базе не встроенный или
// его и папки карты в базе нет.
func (t *Trusted) DefaultMap(ctx context.Context) (*DefaultMap, error) {
	org, slug := t.d.Builtin.Catalog().defaultMap()
	if slug == "" {
		return nil, nil
	}
	p, err := t.d.Projects.GetByOrg(ctx, org)
	switch {
	case errors.Is(err, ErrNotFound):
		return nil, nil
	case err != nil:
		return nil, err
	case p.Origin != OriginBuiltin:
		return nil, nil
	}
	folders, err := t.d.Folders.List(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(folders, func(f *MapFolder) bool { return f.Slug == slug })
	if i < 0 {
		return nil, nil
	}
	return &DefaultMap{Project: p, Folder: folders[i]}, nil
}

// StaleBuiltinMaps — карты встроенного проекта, которые приложение берёт из образа заново: папку не трогали после
// загрузки приложением loader (MapFolder.Pristine), а карты нет в описи или её файлы в образе другие. Проект не
// встроенный — пусто.
func (t *Trusted) StaleBuiltinMaps(ctx context.Context, projectID, loader string) ([]string, error) {
	p, err := t.d.Projects.GetByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	folders := []*MapFolder{}
	if p.Origin == OriginBuiltin {
		folders, err = t.d.Folders.List(ctx, projectID)
	}
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, f := range folders {
		if stale(ctx, t.d, p, f, loader) {
			out = append(out, f.Slug)
		}
	}
	return out, nil
}

// BeginRetireBuiltinMap — папка карты slug встроенного проекта под замком строки до конца транзакции вызывающего: true —
// карту всё ещё пора взять из образа заново (StaleBuiltinMaps), её можно убрать. Проект не встроенный или папки нет —
// ErrNotFound.
func (t *Trusted) BeginRetireBuiltinMap(ctx context.Context, projectID, slug, loader string) (bool, error) {
	p, err := builtinProject(ctx, t.d, projectID)
	if err != nil {
		return false, err
	}
	f, err := t.d.Folders.GetForUpdate(ctx, projectID, slug)
	if err != nil {
		return false, err
	}
	return stale(ctx, t.d, p, f, loader), nil
}

// RetireBuiltinMap — папка карты slug встроенного проекта уходит из базы, файлы её папки — с диска, в транзакции
// вызывающего после BeginRetireBuiltinMap: файл, сохранённый мимо приложения с тех пор, — ErrFilesChanged, ничего не
// убрано.
func (t *Trusted) RetireBuiltinMap(ctx context.Context, projectID, slug string) error {
	p, err := builtinProject(ctx, t.d, projectID)
	if err != nil {
		return err
	}
	files, err := t.d.Fork.ReadFolder(ctx, p.Strategy, slug)
	if err != nil {
		return err
	}
	gone, seen := []MapFile{}, []Fingerprint{}
	for _, f := range files {
		if !f.Absent {
			gone = append(gone, MapFile{Name: f.Name, Absent: true})
			seen = append(seen, Fingerprints([]MapFile{f.MapFile})[0])
		}
	}
	if err := t.d.Folders.Delete(ctx, projectID, slug); err != nil {
		return err
	}
	return t.d.Fork.Write(ctx, p.Strategy, gone, seen)
}

// builtinProject — встроенный проект projectID; проект не встроенный — ErrNotFound.
func builtinProject(ctx context.Context, d TrustedDeps, projectID string) (*Project, error) {
	p, err := d.Projects.GetByID(ctx, projectID)
	switch {
	case err != nil:
		return nil, err
	case p.Origin != OriginBuiltin:
		return nil, ErrNotFound
	}
	return p, nil
}

// stale — карту f встроенного проекта p пора взять из образа заново: её не трогали после загрузки приложением loader,
// а в описи её нет или её файлы в образе другие. Файлы папки не прочесть — нет: при сомнении карту не трогают.
func stale(ctx context.Context, d TrustedDeps, p *Project, f *MapFolder, loader string) bool {
	disk, err := d.Fork.ReadMap(ctx, p.Strategy, f.Slug)
	if err != nil || !f.Pristine(loader, Fingerprints(disk)) {
		return false
	}
	image := d.Builtin.Image(p.Org, f.Slug)
	if image == nil {
		return true
	}
	files := make([]MapFile, 0, len(MapFiles(f.Slug)))
	for _, name := range MapFiles(f.Slug) {
		file := MapFile{Name: name, Absent: true}
		if i := slices.IndexFunc(image, func(m MapFile) bool { return m.Name == name }); i >= 0 {
			file = image[i]
		}
		files = append(files, file)
	}
	return len(f.Compare(Fingerprints(files)).Changed) > 0
}
