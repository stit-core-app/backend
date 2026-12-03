package module

import (
	"go.uber.org/fx"

	"git.stit.tech/stit-core-app/backend/internal/domain/comment"
	"git.stit.tech/stit-core-app/backend/internal/domain/comment/infra/commentsfile"
	commentpg "git.stit.tech/stit-core-app/backend/internal/domain/comment/infra/postgres"
)

var Module = fx.Module(
	"internal/domain/comment/module",
	fx.Provide(
		commentpg.NewRepository,
		commentsfile.New,
		comment.NewTrusted,
	),
)
