//go:build integration

package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core/golibinfra/testkit"

	"git.stit.tech/stit-core-app/backend/cmd/migrate/sources"
	"git.stit.tech/stit-core-app/backend/internal/testkit/repopath"
)

// Лесенка источников cmd/migrate в порядке прогона: down каждой версии возвращает схему ровно к
// состоянию до её up, повторный up воспроизводит схему версии, весь источник откатывается до нуля.
func TestMigrations_Ladder(t *testing.T) {
	t.Parallel()
	testkit.MigrationLadder(t, testkit.WithMigrations(sources.Kits...), testkit.WithMigrationsDir(repopath.Migrations()))
}

// Таблиц ссылок из писем после миграций нет: подтверждения адреса и сброса пароля по почте в сервисе нет.
func TestMigrations_NoMailLinkTables(t *testing.T) {
	t.Parallel()
	pg := testkit.StartPostgres(t, testkit.WithMigrations(sources.Kits...), testkit.WithMigrationsDir(repopath.Migrations()))
	for _, table := range []string{"password_resets", "email_verifications"} {
		var found *string
		require.NoError(t, pg.Pool(t).QueryRow(t.Context(), `SELECT to_regclass($1)::text`, table).Scan(&found))
		require.Nil(t, found, "the migrations drop %s", table)
	}
}
