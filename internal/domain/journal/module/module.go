package module

import (
	"go.uber.org/fx"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal/infra/changesfile"
	journalpg "git.stit.tech/stit-core-app/backend/internal/domain/journal/infra/postgres"
)

var Module = fx.Module(
	"internal/domain/journal/module",
	fx.Provide(
		journalpg.NewRepository,
		changesfile.New,
		journal.NewTrusted,
	),
)
