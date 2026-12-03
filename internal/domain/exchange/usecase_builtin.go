package exchange

import (
	"context"
	"slices"
)

// builtinLoader — кто загрузил карту встроенного проекта: приложение, на старте и по таймеру.
const builtinLoader = "приложение"

// LoadBuiltinProject — встроенные проекты на старте и по таймеру: они заведены, файлы карт описи, которых нет в базе,
// лежат в их папках, а карты папок, которых нет в базе, загружены из файлов после проверки утилитой слоя — каждая своей
// транзакцией. Встроенных проектов на этом устройстве нет — ничего. Отказ карты — в лог, следующие грузятся.
func (uc *Usecase) LoadBuiltinProject(ctx context.Context) error {
	ids, err := uc.d.Builtin.Ensure(ctx)
	if err != nil {
		return err
	}
	for _, projectID := range ids {
		if err := uc.loadBuiltinMaps(ctx, projectID); err != nil {
			return err
		}
	}
	return nil
}

// loadBuiltinMaps — карты папки встроенного проекта, которых нет в базе, — каждая своей транзакцией; отказ карты — в
// лог, следующие грузятся.
func (uc *Usecase) loadBuiltinMaps(ctx context.Context, projectID string) error {
	slugs, err := uc.d.Strategy.Maps(ctx, projectID)
	if err != nil {
		return err
	}
	loaded, err := uc.d.Folders.Loaded(ctx, projectID)
	if err != nil {
		return err
	}
	for _, slug := range slugs {
		if slices.Contains(loaded, slug) {
			continue
		}
		if err := uc.loadBuiltin(ctx, projectID, slug); err != nil {
			uc.d.Log.Warn(ctx, "built-in map not loaded", "project_id", projectID, "map", slug, "error", err.Error())
			continue
		}
		uc.d.Log.Info(ctx, "built-in map loaded", "project_id", projectID, "map", slug)
	}
	return nil
}

// loadBuiltin — карта slug встроенного проекта из файлов его папки, как у «сборки», но папка карты заводится с
// доступом по описи с первой записи в базе.
func (uc *Usecase) loadBuiltin(ctx context.Context, projectID, slug string) error {
	_, files, err := uc.d.Strategy.Check(ctx, projectID, slug)
	if err != nil {
		return err
	}
	layer := "docs/xpm/" + slug + "/"
	saveJournal, err := uc.d.Journals.PrepareJournal(ctx, projectID, slug, data(files, layer+"map.changes.yaml"))
	if err != nil {
		return err
	}
	saveMap, err := uc.d.Maps.PrepareMap(ctx, projectID, slug, data(files, layer+"map.yaml"))
	if err != nil {
		return err
	}
	saveComments, err := uc.d.Comments.PrepareComments(ctx, projectID, slug, data(files, layer+"map.comments.yaml"))
	if err != nil {
		return err
	}
	stamp := Stamp{By: builtinLoader, At: uc.d.Clock.Now()}
	return uc.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		err := saveJournal(txCtx)
		if err == nil {
			err = saveMap(txCtx)
		}
		if err == nil {
			err = saveComments(txCtx)
		}
		if err == nil {
			err = uc.d.Builtin.Record(txCtx, projectID, slug, files, stamp)
		}
		return err
	})
}
