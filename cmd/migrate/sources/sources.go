// Package sources — источники миграций сервиса: один список на cmd/migrate и тесты, которые
// поднимают БД как прод.
package sources

import (
	auditpg "git.stit.tech/stit-core/golibinfra/auditkit/pgstore"
	sessionpg "git.stit.tech/stit-core/golibinfra/authnkit/session/pgstore"
	bruteforcepg "git.stit.tech/stit-core/golibinfra/bruteforcekit/pgstore"
	"git.stit.tech/stit-core/golibinfra/pgkit"

	useroutbox "git.stit.tech/stit-core-app/backend/internal/domain/user/infra/outbox"
	verifoutbox "git.stit.tech/stit-core-app/backend/internal/domain/verification/infra/outbox"
)

// Kits — таблицы китов и outbox доменов, у каждого своя schema_migrations_<source>; накатываются раньше миграций
// приложения: те могут опираться на их таблицы.
var Kits = []pgkit.Source{
	sessionpg.Migrations,
	bruteforcepg.Migrations,
	auditpg.Migrations,
	useroutbox.Migrations,
	verifoutbox.Migrations,
}
