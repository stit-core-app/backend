package module

import (
	"go.uber.org/fx"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	exchangehttp "git.stit.tech/stit-core-app/backend/internal/domain/exchange/delivery/http"
	appconfig "git.stit.tech/stit-core-app/backend/internal/platform/config"
	"git.stit.tech/stit-core/golibinfra/timerkit"
)

var Module = fx.Module(
	"internal/domain/exchange/module",
	fx.Provide(
		newProjectAdapter,
		func(a *projectAdapter) exchange.Strategy { return a },
		func(a *projectAdapter) exchange.Folders { return a },
		newMapsAdapter,
		func(a *mapsAdapter) exchange.MapRestorer { return a },
		func(a *mapsAdapter) exchange.MapReader { return a },
		func(a *mapsAdapter) exchange.MapEditor { return a },
		func(a *mapsAdapter) exchange.MapPlanner { return a },
		newJournalsAdapter,
		func(a *journalsAdapter) exchange.JournalRestorer { return a },
		func(a *journalsAdapter) exchange.JournalReader { return a },
		func(a *journalsAdapter) exchange.JournalWriter { return a },
		newCommentsAdapter,
		func(a *commentsAdapter) exchange.CommentRestorer { return a },
		func(a *commentsAdapter) exchange.CommentReader { return a },
		func(a *commentsAdapter) exchange.CommentWriter { return a },
		newUsersAdapter,
		func(a *usersAdapter) exchange.Signatures { return a },
		newBuiltinAdapter,
		func(a *builtinAdapter) exchange.Builtin { return a },
		newFindingsAdapter,
		func(a *findingsAdapter) exchange.Findings { return a },
		exchange.NewPolicy,
		exchange.NewUsecase,
		exchangehttp.NewHandler,
		func(u *exchange.Usecase) exchangehttp.Usecase { return u },
	),
	timerkit.ProvideJob(newWriteFilesJob),
	timerkit.ProvideJob(newBuiltinJob),
)

// newWriteFilesJob — файлы карт догоняют базу при старте сервиса и по таймеру MAP_FILES_CATCHUP_INTERVAL.
func newWriteFilesJob(uc *exchange.Usecase, a *appconfig.App) timerkit.Job {
	return timerkit.Job{Name: "exchange.map_files_catchup", Interval: a.MapFilesCatchupInterval, RunOnStart: true, Run: uc.WriteBehindMaps}
}

// newBuiltinJob — встроенный проект и карты его папки, которых нет в базе: при старте сервиса и по таймеру
// MAP_FILES_CATCHUP_INTERVAL.
func newBuiltinJob(uc *exchange.Usecase, a *appconfig.App) timerkit.Job {
	return timerkit.Job{Name: "exchange.builtin_project", Interval: a.MapFilesCatchupInterval, RunOnStart: true, Run: uc.LoadBuiltinProject}
}
