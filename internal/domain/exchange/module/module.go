package module

import (
	"go.uber.org/fx"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	exchangehttp "git.stit.tech/stit-core-app/backend/internal/domain/exchange/delivery/http"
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
		newJournalsAdapter,
		func(a *journalsAdapter) exchange.JournalRestorer { return a },
		func(a *journalsAdapter) exchange.JournalReader { return a },
		func(a *journalsAdapter) exchange.JournalWriter { return a },
		newUsersAdapter,
		func(a *usersAdapter) exchange.Signatures { return a },
		exchange.NewPolicy,
		exchange.NewUsecase,
		exchangehttp.NewHandler,
		func(u *exchange.Usecase) exchangehttp.Usecase { return u },
	),
)
