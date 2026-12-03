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
