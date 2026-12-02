package module

import (
	"go.uber.org/fx"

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
	),
)
