//go:build integration

package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core/golibinfra/authnkit/session"
	sessionpg "git.stit.tech/stit-core/golibinfra/authnkit/session/pgstore"
	"git.stit.tech/stit-core/golibinfra/logkit"
	"git.stit.tech/stit-core/golibinfra/testkit"

	"git.stit.tech/stit-core-app/backend/cmd/migrate/sources"
	"git.stit.tech/stit-core-app/backend/internal/domain/user"
	userpg "git.stit.tech/stit-core-app/backend/internal/domain/user/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/internal/testkit/repopath"
)

// seedEnv — БД со схемой прода и env seed-admin для адреса email. Без t.Parallel: t.Setenv.
func seedEnv(t *testing.T, email string) *testkit.PostgresFixture {
	t.Helper()
	pg := testkit.StartPostgres(t, testkit.WithMigrations(sources.Kits...), testkit.WithMigrationsDir(repopath.Migrations()))
	t.Setenv("PG_DSN", pg.DSN)
	t.Setenv("SEED_ADMIN_EMAIL", email)
	t.Setenv("SEED_ADMIN_PASSWORD", "admin-password-1")
	return pg
}

// Повышение до admin закрывает прежние сессии учётной записи: токен, выданный до него, не получит прав
// admin при обновлении сессии (SEC-07).
func TestRun_PromotionClosesSessions(t *testing.T) {
	pg := seedEnv(t, "Admin@Example.com")
	db := pg.DB(t)
	var id string
	require.NoError(t, db.QueryRow(
		t.Context(),
		`INSERT INTO users (email, password_hash, name, status, role) VALUES ('admin@example.com', 'x', 'Early', 'active', 'client') RETURNING id`,
	).Scan(&id))
	store, err := sessionpg.NewStore(session.Config{IdleTTL: time.Hour, AbsoluteTTL: time.Hour, CleanupInterval: time.Hour}, db)
	require.NoError(t, err)
	tok, err := store.Issue(t.Context(), id)
	require.NoError(t, err)

	require.Equal(t, 0, run(t.Context(), logkit.Nop()))

	var role string
	require.NoError(t, db.QueryRow(t.Context(), `SELECT role FROM users WHERE id = $1`, id).Scan(&role))
	require.Equal(t, "admin", role, "the account with this address is promoted")
	_, err = store.Rotate(t.Context(), tok.Value)
	require.ErrorIs(t, err, session.ErrInvalid, "the session opened before the promotion is closed")
}

// Повышение и закрытие сессий — одна транзакция: сбой закрытия откатывает и роль, и пароль.
func TestRun_RevokeFailureRollsBackPromotion(t *testing.T) {
	pg := seedEnv(t, "admin@example.com")
	db := pg.DB(t)
	var id string
	require.NoError(t, db.QueryRow(
		t.Context(),
		`INSERT INTO users (email, password_hash, name, status, role) VALUES ('admin@example.com', 'x', 'Early', 'active', 'client') RETURNING id`,
	).Scan(&id))
	_, err := db.Exec(t.Context(), `ALTER TABLE authn_sessions RENAME TO authn_sessions_offline`)
	require.NoError(t, err)

	require.Equal(t, 1, run(t.Context(), logkit.Nop()))

	var role, hash string
	require.NoError(t, db.QueryRow(t.Context(), `SELECT role, password_hash FROM users WHERE id = $1`, id).Scan(&role, &hash))
	require.Equal(t, "client", role, "the promotion rolls back with the failed revocation")
	require.Equal(t, "x", hash)
}

// Адрес и имя admin — по правилам сущности user: учётной записи вне этих правил seed не заводит.
func TestRun_RejectsAdminOutsideUserRules(t *testing.T) {
	pg := seedEnv(t, "admin@example.com")
	for _, tc := range []struct{ name, email, adminName string }{
		{"space before the address", " admin@example.com", "Admin"},
		{"tab after the address", "admin@example.com\t", "Admin"},
		{"no-break space after the address", "admin@example.com\u00a0", "Admin"},
		{"address with a display name", "Admin <admin@example.com>", "Admin"},
		{"not an address", "not an address", "Admin"},
		{"name over 200 characters", "admin@example.com", strings.Repeat("я", 201)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("SEED_ADMIN_EMAIL", tc.email)
			t.Setenv("SEED_ADMIN_NAME", tc.adminName)
			require.Equal(t, 1, run(t.Context(), logkit.Nop()))
		})
	}
	var users int
	require.NoError(t, pg.DB(t).QueryRow(t.Context(), `SELECT count(*) FROM users`).Scan(&users))
	require.Zero(t, users, "a refused seed writes nothing")
}

// Пароль admin — по правилу пароля продукта: со слабым паролем seed учётную запись не заводит и не повышает.
func TestRun_RejectsWeakPassword(t *testing.T) {
	pg := seedEnv(t, "admin@example.com")
	t.Setenv("SEED_ADMIN_PASSWORD", "1")

	require.Equal(t, 1, run(t.Context(), logkit.Nop()))

	var users int
	require.NoError(t, pg.DB(t).QueryRow(t.Context(), `SELECT count(*) FROM users`).Scan(&users))
	require.Zero(t, users, "a refused seed writes nothing")
}

// Повышение — изменение учётной записи: версия строки растёт (ссылка сброса, выданная до него, пароль не меняет), а
// запись о нём — в аудите.
func TestRun_PromotionIsVersionedAndAudited(t *testing.T) {
	pg := seedEnv(t, "admin@example.com")
	db := pg.DB(t)
	var id string
	require.NoError(t, db.QueryRow(
		t.Context(),
		`INSERT INTO users (email, password_hash, name, status, role) VALUES ('admin@example.com', 'x', 'Early', 'active', 'client') RETURNING id`,
	).Scan(&id))

	require.Equal(t, 0, run(t.Context(), logkit.Nop()))

	var version, audited int
	require.NoError(t, db.QueryRow(t.Context(), `SELECT version FROM users WHERE id = $1`, id).Scan(&version))
	require.Equal(t, 2, version, "the promotion is a change of the account")
	require.NoError(t, db.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE action = 'seed_admin' AND resource_id = $1`, id).Scan(&audited))
	require.Equal(t, 1, audited, "the promotion is in the audit")
}

// Первый запуск заводит admin с подтверждённым адресом, повторный идемпотентен: admin с этим адресом один.
func TestRun_CreatesAdminOnce(t *testing.T) {
	pg := seedEnv(t, "admin@example.com")
	type account struct {
		role     string
		verified bool
	}
	accounts := func() []account {
		rows, err := pg.DB(t).Query(t.Context(), `SELECT role, email_verified FROM users WHERE LOWER(email) = 'admin@example.com' AND status = 'active'`)
		require.NoError(t, err)
		var got []account
		for rows.Next() {
			var a account
			require.NoError(t, rows.Scan(&a.role, &a.verified))
			got = append(got, a)
		}
		require.NoError(t, rows.Err())
		return got
	}

	require.Equal(t, 0, run(t.Context(), logkit.Nop()))
	require.Equal(t, []account{{role: "admin", verified: true}}, accounts(), "the first run creates an admin with a verified address: the operator gave it")

	require.Equal(t, 0, run(t.Context(), logkit.Nop()))
	require.Equal(t, []account{{role: "admin", verified: true}}, accounts(), "the second run creates nothing")
}

// Учётная запись у сервиса одна: есть запись с другим адресом — seed отказывает, ничего не пишет и подсказывает, что
// новый пароль и снятие блокировки — запуск с её адресом. Удалённая запись учётной записью не считается.
func TestRun_RefusesAnotherAccount(t *testing.T) {
	pg := seedEnv(t, "admin@example.com")
	db := pg.DB(t)
	var id string
	require.NoError(t, db.QueryRow(
		t.Context(),
		`INSERT INTO users (email, password_hash, name, status, role) VALUES ('owner@example.com', 'x', 'Owner', 'active', 'admin') RETURNING id`,
	).Scan(&id))
	_, err := db.Exec(t.Context(),
		`INSERT INTO users (email, password_hash, name, status, role) VALUES ('gone@example.com', 'x', 'Gone', 'deleted', 'client')`)
	require.NoError(t, err)
	var out strings.Builder
	log, err := logkit.New(logkit.Config{Level: "info"}, logkit.WithWriter(&out))
	require.NoError(t, err)

	require.Equal(t, 1, run(t.Context(), log))

	require.Contains(t, out.String(), "run seed-admin with that address to set a new password and unblock it")
	var accounts, version int
	require.NoError(t, db.QueryRow(t.Context(), `SELECT count(*) FROM users WHERE status <> 'deleted'`).Scan(&accounts))
	require.Equal(t, 1, accounts, "no second account")
	require.NoError(t, db.QueryRow(t.Context(), `SELECT version FROM users WHERE id = $1`, id).Scan(&version))
	require.Equal(t, 1, version, "the account stays as it was")
}

// Заведение — под блокировкой: пока другая транзакция держит её и заводит учётную запись с другим адресом, seed ждёт,
// а после её коммита отказывает — два запуска разом учётную запись заводят одну.
func TestRun_WaitsForAccountCreation(t *testing.T) {
	pg := seedEnv(t, "admin@example.com")
	db := pg.DB(t)
	repo, tx := userpg.NewRepository(db), pg.Transactor(t)
	hold, held, done, seeded := make(chan struct{}), make(chan error, 1), make(chan error, 1), make(chan int, 1)
	go func() {
		done <- tx.WithTx(t.Context(), func(txCtx context.Context) error {
			err := repo.LockAccountCreation(txCtx)
			if err == nil {
				var owner *user.User
				if owner, err = user.NewUser("owner@example.com", "x", "Owner", identity.RoleAdmin); err == nil {
					err = repo.Insert(txCtx, owner)
				}
			}
			held <- err
			if err != nil {
				return err
			}
			// Провал теста отменяет txCtx: транзакция отпускает соединение, и закрытие пула в Cleanup не виснет.
			select {
			case <-hold:
			case <-txCtx.Done():
			}
			return nil
		})
	}()
	require.NoError(t, <-held)

	go func() { seeded <- run(t.Context(), logkit.Nop()) }()
	require.Eventually(t, func() bool {
		var waiting int
		// Сервер Postgres бывает общим для прогонов (TESTKIT_SHARED): ждущие чужих баз не в счёт.
		err := db.QueryRow(t.Context(),
			`SELECT count(*) FROM pg_stat_activity WHERE wait_event = 'advisory' AND datname = current_database()`).Scan(&waiting)
		return err == nil && waiting == 1
	}, 30*time.Second, 50*time.Millisecond, "seed waits for the lock of account creation")
	close(hold)
	require.NoError(t, <-done)
	require.Equal(t, 1, <-seeded, "after the account of the first run seed refuses")

	var accounts int
	require.NoError(t, db.QueryRow(t.Context(), `SELECT count(*) FROM users WHERE status <> 'deleted'`).Scan(&accounts))
	require.Equal(t, 1, accounts, "one account")
}

// Без адреса или пароля seed не стартует и ничего не пишет: оператор видит, каких переменных не хватает, а не
// отказ правила домена после подключения к БД.
func TestRun_RequiresAddressAndPassword(t *testing.T) {
	pg := seedEnv(t, "admin@example.com")
	for _, unset := range []string{"SEED_ADMIN_EMAIL", "SEED_ADMIN_PASSWORD"} {
		t.Run(unset, func(t *testing.T) {
			t.Setenv(unset, "")
			var out strings.Builder
			log, err := logkit.New(logkit.Config{Level: "info"}, logkit.WithWriter(&out))
			require.NoError(t, err)
			require.Equal(t, 1, run(t.Context(), log))
			require.Contains(t, out.String(), "SEED_ADMIN_EMAIL, SEED_ADMIN_PASSWORD are required")
		})
	}
	var users int
	require.NoError(t, pg.DB(t).QueryRow(t.Context(), `SELECT count(*) FROM users`).Scan(&users))
	require.Zero(t, users)
}

// Удалённая учётная запись с тем же адресом адрес не держит: seed заводит нового admin, а удалённую не
// повышает и не оживляет.
func TestRun_DeletedAccountKeepsNothing(t *testing.T) {
	pg := seedEnv(t, "admin@example.com")
	db := pg.DB(t)
	var deletedID string
	require.NoError(t, db.QueryRow(
		t.Context(),
		`INSERT INTO users (email, password_hash, name, status, role) VALUES ('admin@example.com', 'x', 'Gone', 'deleted', 'client') RETURNING id`,
	).Scan(&deletedID))

	require.Equal(t, 0, run(t.Context(), logkit.Nop()))

	var status, role string
	require.NoError(t, db.QueryRow(t.Context(), `SELECT status, role FROM users WHERE id = $1`, deletedID).Scan(&status, &role))
	require.Equal(t, []string{"deleted", "client"}, []string{status, role}, "the deleted account stays as it was")
	var admins int
	require.NoError(t, db.QueryRow(
		t.Context(),
		`SELECT count(*) FROM users WHERE LOWER(email) = 'admin@example.com' AND role = 'admin' AND status = 'active' AND id <> $1`, deletedID,
	).Scan(&admins))
	require.Equal(t, 1, admins, "a new admin is created")
}

// Поиск — под FOR UPDATE: повышение ждёт чужую блокировку строки учётной записи и решает по её итогу —
// учётную запись, удалённую, пока seed ждал, не повышает, а заводит нового admin.
func TestRun_WaitsForLockedAccount(t *testing.T) {
	pg := seedEnv(t, "admin@example.com")
	db := pg.DB(t)
	var id string
	require.NoError(t, db.QueryRow(
		t.Context(),
		`INSERT INTO users (email, password_hash, name, status, role) VALUES ('admin@example.com', 'x', 'Early', 'active', 'client') RETURNING id`,
	).Scan(&id))
	deletion, err := pg.Pool(t).Begin(t.Context())
	require.NoError(t, err)
	_, err = deletion.Exec(t.Context(), `UPDATE users SET status = 'deleted' WHERE id = $1`, id)
	require.NoError(t, err)

	done := make(chan int, 1)
	go func() { done <- run(t.Context(), logkit.Nop()) }()
	require.Eventually(t, func() bool {
		var waiting int
		err := db.QueryRow(t.Context(),
			`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%users%'`).Scan(&waiting)
		return err == nil && waiting == 1
	}, 30*time.Second, 50*time.Millisecond, "seed waits for the lock on the account row")
	require.NoError(t, deletion.Commit(t.Context()))
	require.Equal(t, 0, <-done)

	var status, role string
	require.NoError(t, db.QueryRow(t.Context(), `SELECT status, role FROM users WHERE id = $1`, id).Scan(&status, &role))
	require.Equal(t, []string{"deleted", "client"}, []string{status, role}, "the account deleted while seed waited is not promoted")
	var admins int
	require.NoError(t, db.QueryRow(
		t.Context(),
		`SELECT count(*) FROM users WHERE LOWER(email) = 'admin@example.com' AND role = 'admin' AND status = 'active'`,
	).Scan(&admins))
	require.Equal(t, 1, admins, "a new admin is created")
}
