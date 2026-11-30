// Command migrate — миграции отдельным шагом, lockstep с образом api: таблицы китов (sources.Kits) и каталог
// PG_MIGRATIONS_PATH, у каждого источника своя таблица версий — миграция кита не сдвигает версии приложения.
package main

import (
	"context"
	"os"
	"slices"

	"git.stit.tech/stit-core/golibinfra/logkit"
	"git.stit.tech/stit-core/golibinfra/pgkit"

	"git.stit.tech/stit-core-app/backend/cmd/migrate/sources"
)

var (
	version = "dev"
	commit  = "unknown"
)

func main() {
	ctx := context.Background()

	log, err := logkit.NewFromEnv()
	if err != nil {
		_, _ = os.Stderr.WriteString("migrate: logger: " + err.Error() + "\n") //nolint:errcheck,forbidigo // логгера нет: stderr — последний канал
		os.Exit(1)
	}
	log.Info(ctx, "starting", "component", "migrate", "version", version, "commit", commit)

	os.Exit(run(ctx, log))
}

func run(ctx context.Context, log logkit.Logger) int {
	if len(os.Args) < 2 {
		log.Error(ctx, "usage: migrate <up|down|version>")
		return 1
	}

	dsn := os.Getenv("PG_DSN")
	if dsn == "" {
		log.Error(ctx, "PG_DSN is required")
		return 1
	}

	// PG_MIGRATIONS_PATH (default /migrations) и PG_MIGRATE_TIMEOUT (2m) — тот же
	// конфиг, что у pgkit.MigrateModule: одна семантика на оба способа прогона.
	cfg, err := pgkit.NewMigrateRunnerConfig()
	if err != nil {
		log.Error(ctx, "migrate config", "error", err)
		return 1
	}
	app := pgkit.DirSource(pgkit.AppSourceName, cfg.Path)
	all := append(slices.Clone(sources.Kits), app)

	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	switch os.Args[1] {
	case "up":
		if err := pgkit.MigrateUpAll(ctx, dsn, cfg.LockTimeout, all...); err != nil {
			log.Error(ctx, "migrate up failed", "error", err)
			return 1
		}
		log.Info(ctx, "migrate up: ok")

	case "down":
		// Откат — одна миграция приложения: схему китов ведёт golibinfra.
		if err := pgkit.MigrateDown(ctx, dsn, cfg.LockTimeout, app); err != nil {
			log.Error(ctx, "migrate down failed", "error", err)
			return 1
		}
		log.Info(ctx, "migrate down: ok")

	case "version":
		for _, src := range all {
			v, dirty, err := pgkit.MigrateVersion(ctx, dsn, src)
			if err != nil {
				log.Error(ctx, "migrate version failed", "source", src.Name, "version", v, "dirty", dirty, "error", err)
				return 1
			}
			log.Info(ctx, "migrate version", "source", src.Name, "version", v)
		}

	default:
		log.Error(ctx, "unknown command", "command", os.Args[1])
		return 1
	}
	return 0
}
