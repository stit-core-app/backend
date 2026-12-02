package exchange

import (
	"context"
	"slices"
)

// builtinLoader — кто загрузил карту встроенного проекта: приложение, на старте и по таймеру.
const builtinLoader = "приложение"

// LoadBuiltinProject — встроенный проект на старте и по таймеру: он заведён, файлы карт описи, которых нет в базе,
// лежат в его папке, а карты папки, которых нет в базе, загружены из файлов после проверки утилитой слоя — каждая своей
// транзакцией. Встроенного проекта на этом устройстве нет — ничего. Отказ карты — в лог, следующие грузятся.
func (uc *Usecase) LoadBuiltinProject(ctx context.Context) error {
	projectID, err := uc.d.Builtin.Ensure(ctx)
	if err != nil || projectID == "" {
		return err
	}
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
// доступом по описи: карта по умолчанию — только для чтения с первой записи в базе.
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
	stamp := Stamp{By: builtinLoader, At: uc.d.Clock.Now()}
	return uc.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		err := saveJournal(txCtx)
		if err == nil {
			err = saveMap(txCtx)
		}
		if err == nil {
			err = uc.d.Builtin.Record(txCtx, projectID, slug, files, stamp)
		}
		return err
	})
}
