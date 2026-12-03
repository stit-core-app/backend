package module

import (
	"go.uber.org/fx"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	projecthttp "git.stit.tech/stit-core-app/backend/internal/domain/project/delivery/http"
	projectpg "git.stit.tech/stit-core-app/backend/internal/domain/project/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/domain/project/infra/strategyfork"
	appconfig "git.stit.tech/stit-core-app/backend/internal/platform/config"
	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
	"git.stit.tech/stit-core/golibinfra/logkit"
)

var Module = fx.Module(
	"internal/domain/project/module",
	fx.Provide(
		projectpg.NewRepository,
		projectpg.NewMapFolderRepository,
		func(a *appconfig.App, log logkit.Logger) layertool.Config {
			return layertool.Config{ProjectsDir: a.ProjectsDir, Log: log}
		},
		strategyfork.New,
		project.NewPolicy,
		project.NewUsecase,
		project.NewTrusted,
		projecthttp.NewHandler,
		func(u *project.Usecase) projecthttp.Usecase { return u },
		func(a *appconfig.App) strategyfork.BuiltinConfig {
			return strategyfork.BuiltinConfig{AppDataDir: a.AppDataDir}
		},
		strategyfork.NewForks,
		func(f *strategyfork.Forks) project.StrategyFork { return f },
		func(f *strategyfork.Forks) project.BuiltinMaps { return f },
		func(j *journal.Trusted) project.MapJournals { return journalsAdapter{journals: j} },
	),
)
