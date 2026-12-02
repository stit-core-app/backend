package project

import (
	"context"
	"errors"
	"slices"
)

// EnsureBuiltinProject — встроенный проект из описи образа: заведён, путь — его папка в папке данных приложения, файлы
// карт описи, которых нет в базе, лежат в ней (лежащие файлы не трогаются). nil — встроенного проекта на этом
// устройстве нет; организацию держит подключённый проект — ErrBuiltInProject.
func (t *Trusted) EnsureBuiltinProject(ctx context.Context) (*Project, error) {
	c := t.d.Builtin.Catalog()
	if c.Root == "" {
		return nil, nil
	}
	p, err := t.d.Projects.GetByOrg(ctx, c.Org)
	inBase := []*MapFolder{}
	switch {
	case errors.Is(err, ErrNotFound):
		p, err = NewBuiltinProject(c.Org, c.Name, c.Root)
	case err == nil && p.Origin != OriginBuiltin:
		return nil, ErrBuiltInProject
	case err == nil:
		inBase, err = t.d.Folders.List(ctx, p.ID)
	}
	if err != nil {
		return nil, err
	}
	if err := t.d.Builtin.Place(ctx, c.missing(inBase)); err != nil {
		return nil, err
	}
	switch {
	case p.ID == "":
		err = t.d.Projects.Insert(ctx, p)
	case p.Strategy != c.Root:
		p.Strategy = c.Root
		err = t.d.Projects.UpdateStrategy(ctx, p)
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
	access, reason := t.d.Builtin.Catalog().access(slug)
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
// нет: встроенного проекта нет на этом устройстве или в базе, в описи нет карты по умолчанию или её нет в базе.
func (t *Trusted) DefaultMap(ctx context.Context) (*DefaultMap, error) {
	c := t.d.Builtin.Catalog()
	slug := c.defaultSlug()
	if c.Root == "" || slug == "" {
		return nil, nil
	}
	p, err := t.d.Projects.GetByOrg(ctx, c.Org)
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
