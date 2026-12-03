package module

import (
	"go.uber.org/fx"

	"git.stit.tech/stit-core-app/backend/internal/domain/finding"
	"git.stit.tech/stit-core-app/backend/internal/domain/finding/infra/findingsfile"
	findingpg "git.stit.tech/stit-core-app/backend/internal/domain/finding/infra/postgres"
)

var Module = fx.Module(
	"internal/domain/finding/module",
	fx.Provide(
		findingpg.NewRepository,
		findingsfile.New,
		finding.NewTrusted,
	),
)
