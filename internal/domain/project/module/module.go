package module

import (
	"go.uber.org/fx"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	projecthttp "git.stit.tech/stit-core-app/backend/internal/domain/project/delivery/http"
	projectpg "git.stit.tech/stit-core-app/backend/internal/domain/project/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/domain/project/infra/strategyfork"
	appconfig "git.stit.tech/stit-core-app/backend/internal/platform/config"
	"git.stit.tech/stit-core-app/backend/internal/platform/layertool"
)

var Module = fx.Module(
	"internal/domain/project/module",
	fx.Provide(
		projectpg.NewRepository,
		projectpg.NewMapFolderRepository,
		func(a *appconfig.App) layertool.Config { return layertool.Config{ProjectsDir: a.ProjectsDir} },
		strategyfork.New,
		project.NewPolicy,
		project.NewUsecase,
		project.NewTrusted,
		projecthttp.NewHandler,
		func(u *project.Usecase) projecthttp.Usecase { return u },
	),
)
