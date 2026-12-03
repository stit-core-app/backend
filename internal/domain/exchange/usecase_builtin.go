package exchange

import (
	"context"
	"slices"
)

// builtinLoader — кто загрузил карту встроенного проекта: приложение, на старте и по таймеру.
const builtinLoader = "приложение"

// LoadBuiltinProject — встроенные проекты на старте и по таймеру: они заведены; карты, которые не трогали после
// загрузки приложением, а в описи образа их нет или их файлы в образе другие, убраны (retireBuiltinMaps); файлы карт
// описи, которых нет в базе, лежат в их папках, а карты папок, которых нет в базе, загружены из файлов после проверки
// утилитой слоя — каждая своей транзакцией. Встроенных проектов на этом устройстве нет — ничего. Отказ карты — в лог,
// следующие идут.
func (uc *Usecase) LoadBuiltinProject(ctx context.Context) error {
	ids, err := uc.d.Builtin.Ensure(ctx)
	if err != nil {
		return err
	}
	retired := false
	for _, projectID := range ids {
		r, err := uc.retireBuiltinMaps(ctx, projectID)
		if err != nil {
			return err
		}
		retired = retired || r
	}
	if retired {
		// Карты описи, убранные ради образа, ложатся в папки заново: их файлов там больше нет.
		if _, err := uc.d.Builtin.Ensure(ctx); err != nil {
			return err
		}
	}
	for _, projectID := range ids {
		if err := uc.loadBuiltinMaps(ctx, projectID); err != nil {
			return err
		}
	}
	return nil
}

// retireBuiltinMaps — карты встроенного проекта, которые пора взять из образа заново, уходят каждая своей транзакцией;
// карту, которую тронули, пока шла проверка, оставляют. Отказ карты — в лог, следующие идут. true — что-то убрано.
func (uc *Usecase) retireBuiltinMaps(ctx context.Context, projectID string) (bool, error) {
	slugs, err := uc.d.Builtin.Stale(ctx, projectID, builtinLoader)
	if err != nil {
		return false, err
	}
	retired := false
	for _, slug := range slugs {
		done, err := uc.retireBuiltin(ctx, projectID, slug)
		switch {
		case err != nil:
			uc.d.Log.Warn(ctx, "built-in map not retired", "project_id", projectID, "map", slug, "error", err.Error())
		case done:
			retired = true
			uc.d.Log.Info(ctx, "built-in map retired", "project_id", projectID, "map", slug)
		}
	}
	return retired, nil
}

// retireBuiltin — карта slug встроенного проекта уходит одной транзакцией под замком папки: журнал, карта, ветки
// комментариев и находки из базы, папка из базы и её файлы с диска; карту, которую тронули после проверки, оставляют
// (false).
func (uc *Usecase) retireBuiltin(ctx context.Context, projectID, slug string) (bool, error) {
	// Веток и находок у ушедшей карты нет — как у карты без их файлов.
	saveComments, err := uc.d.Comments.PrepareComments(ctx, projectID, slug, nil)
	if err != nil {
		return false, err
	}
	saveFindings, err := uc.d.Findings.PrepareFindings(ctx, projectID, slug, nil)
	if err != nil {
		return false, err
	}
	retired := false
	err = uc.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		due, err := uc.d.Builtin.BeginRetire(txCtx, projectID, slug, builtinLoader)
		if err != nil || !due {
			return err
		}
		if err := uc.d.Journals.DeleteJournal(txCtx, projectID, slug); err != nil {
			return err
		}
		if err := uc.d.Maps.DeleteMap(txCtx, projectID, slug); err != nil {
			return err
		}
		if err := saveComments(txCtx); err != nil {
			return err
		}
		if err := saveFindings(txCtx); err != nil {
			return err
		}
		retired = true
		return uc.d.Builtin.Retire(txCtx, projectID, slug)
	})
	return retired, err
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
	saveFindings, err := uc.d.Findings.PrepareFindings(ctx, projectID, slug, data(files, layer+"map.findings.yaml"))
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
			err = saveFindings(txCtx)
		}
		if err == nil {
			err = uc.d.Builtin.Record(txCtx, projectID, slug, files, stamp)
		}
		return err
	})
}
