package exchange

import "context"

// WriteBehindMaps — файлы карт всех проектов догоняют базу: при старте сервиса и по таймеру. Отказ одной карты — в
// лог, остальные пишутся.
func (uc *Usecase) WriteBehindMaps(ctx context.Context) error {
	folders, err := uc.d.Folders.Behind(ctx)
	if err != nil {
		return err
	}
	for _, f := range folders {
		uc.writeFiles(ctx, f.ProjectID, f.Slug)
	}
	return nil
}

// writeFiles — файлы карты slug проекта догоняют базу шагом после записи в неё: отказ записанного не отменяет — он в
// логе, а файлы допишет таймер.
func (uc *Usecase) writeFiles(ctx context.Context, projectID, slug string) {
	if err := uc.mapFiles(ctx, projectID, slug); err != nil {
		uc.d.Log.Warn(ctx, "map files not written", "project_id", projectID, "map", slug, "error", err)
	}
}

// mapFiles — под замком папки: файлы отстают от базы — карта, файлы правок и комментариев из базы и map.md ложатся в
// папку проекта.
func (uc *Usecase) mapFiles(ctx context.Context, projectID, slug string) error {
	return uc.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		behind, err := uc.d.Folders.BeginFilesWrite(txCtx, projectID, slug)
		if err != nil || !behind {
			return err
		}
		files, err := uc.export(txCtx, projectID, slug)
		if err != nil {
			return err
		}
		written, err := uc.d.Folders.WriteFiles(txCtx, projectID, slug, files, uc.d.Clock.Now())
		switch {
		case err != nil:
		case written:
			uc.d.Log.Info(txCtx, "map files written", "project_id", projectID, "map", slug)
		default:
			uc.d.Log.Warn(txCtx, "map files changed outside the application: not written", "project_id", projectID, "map", slug)
		}
		return err
	})
}

// export — карта slug проекта, файл правок её журнала и файл комментариев из базы, как они ложатся в файлы карты;
// журнала или веток нет — такого файла nil.
func (uc *Usecase) export(ctx context.Context, projectID, slug string) (MapExport, error) {
	m, err := uc.d.MapRead.Map(ctx, projectID, slug)
	if err != nil {
		return MapExport{}, err
	}
	changes, err := uc.d.Changes.File(ctx, projectID, slug)
	if err != nil {
		return MapExport{}, err
	}
	comments, err := uc.d.Posts.File(ctx, projectID, slug)
	if err != nil {
		return MapExport{}, err
	}
	return MapExport{Source: m.Source, Changes: changes, Comments: comments}, nil
}
