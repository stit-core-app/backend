package module

import (
	"go.uber.org/fx"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/mapfile"
	xpmpg "git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/postgres"
)

var Module = fx.Module(
	"internal/domain/xpm/module",
	fx.Provide(
		xpmpg.NewRepository,
		mapfile.New,
		xpm.NewTrusted,
	),
)
