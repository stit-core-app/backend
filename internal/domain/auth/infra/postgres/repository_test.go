//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/auth"
	authpg "git.stit.tech/stit-core-app/backend/internal/domain/auth/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/testkit/repopath"
	"git.stit.tech/stit-core/golibinfra/authnkit/session"
	sessionpg "git.stit.tech/stit-core/golibinfra/authnkit/session/pgstore"
	"git.stit.tech/stit-core/golibinfra/clockkit"
	"git.stit.tech/stit-core/golibinfra/idkit"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit"
)

var (
	signedIn      = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	sessionConfig = session.Config{IdleTTL: time.Hour, AbsoluteTTL: 24 * time.Hour, CleanupInterval: time.Hour, RetryWindow: 30 * time.Second}
)

// setup — база, как у сервиса: таблица метки ссылается на сессии кита, его источник накатывается раньше.
func setup(t *testing.T) (*testkit.PostgresFixture, auth.AgentSessions, *sessionpg.Store, *clockkit.Tickable) {
	t.Helper()
	pg := testkit.StartPostgres(t, testkit.WithMigrations(sessionpg.Migrations), testkit.WithMigrationsDir(repopath.Migrations()))
	clock := clockkit.NewTickable(signedIn)
	sessions, err := sessionpg.NewStore(sessionConfig, pg.DB(t), sessionpg.WithClock(clock))
	require.NoError(t, err)
	return pg, authpg.NewAgentSessions(pg.DB(t)), sessions, clock
}

// issue открывает сессию кита и отдаёт её ID.
func issue(ctx context.Context, t *testing.T, sessions *sessionpg.Store) string {
	t.Helper()
	token, err := sessions.Issue(ctx, "u1")
	require.NoError(t, err)
	return token.SessionID
}

// Метка — у своей сессии: соседняя сессия того же пользователя её не получает.
func TestInsertExists(t *testing.T) {
	t.Parallel()
	_, marks, sessions, _ := setup(t)
	ctx := context.Background()
	agent, human := issue(ctx, t, sessions), issue(ctx, t, sessions)

	require.NoError(t, marks.Insert(ctx, agent))
	got, err := marks.Exists(ctx, agent)
	require.NoError(t, err)
	require.True(t, got)
	got, err = marks.Exists(ctx, human)
	require.NoError(t, err)
	require.False(t, got, "the mark stays with its session")

	err = marks.Insert(ctx, idkit.NewV7())
	require.True(t, pgkit.IsForeignKeyViolation(err), "a session the kit has not opened gets no mark: %v", err)
}

// Вход пишет метку в своей транзакции: откат входа не оставляет ни сессии, ни метки.
func TestInsert_InLoginTransaction(t *testing.T) {
	t.Parallel()
	pg, marks, sessions, _ := setup(t)
	ctx := context.Background()
	errRollback := errors.New("rollback")
	var id string

	err := pg.Transactor(t).WithTx(ctx, func(txCtx context.Context) error {
		id = issue(txCtx, t, sessions)
		require.NoError(t, marks.Insert(txCtx, id), "the session of the same transaction takes the mark")
		got, err := marks.Exists(txCtx, id)
		require.NoError(t, err)
		require.True(t, got)
		return errRollback
	})
	require.ErrorIs(t, err, errRollback)
	got, err := marks.Exists(ctx, id)
	require.NoError(t, err)
	require.False(t, got, "a rolled back login leaves no mark")
	var opened int
	require.NoError(t, pg.Pool(t).QueryRow(ctx, `SELECT count(*) FROM authn_sessions WHERE id = $1`, id).Scan(&opened))
	require.Zero(t, opened, "the kit opens the session in the transaction of the login: the rollback leaves no session")
}

// Метка живёт, пока жива сессия: очистка кита удаляет сессию с истёкшим сроком вместе с меткой.
func TestExists_SessionCleanedUp(t *testing.T) {
	t.Parallel()
	pg, marks, sessions, clock := setup(t)
	ctx := context.Background()
	id := issue(ctx, t, sessions)
	require.NoError(t, marks.Insert(ctx, id))

	clock.Advance(sessionConfig.AbsoluteTTL + time.Second)
	require.NoError(t, sessions.Cleanup(ctx), "the cleanup of the kit deletes a marked session")
	got, err := marks.Exists(ctx, id)
	require.NoError(t, err)
	require.False(t, got)
	var rows int
	require.NoError(t, pg.Pool(t).QueryRow(ctx, `SELECT count(*) FROM agent_sessions`).Scan(&rows))
	require.Zero(t, rows, "the mark goes with its session")
}

// ID сессии выдаёт кит, а не клиент: чужой формат и сбой базы — ошибка с причиной, а не «метки нет».
func TestErrors(t *testing.T) {
	t.Parallel()
	_, marks, _, _ := setup(t)

	require.ErrorContains(t, marks.Insert(context.Background(), "not-a-uuid"), "insert agent session")
	_, err := marks.Exists(context.Background(), "not-a-uuid")
	require.ErrorContains(t, err, "agent session exists")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, marks.Insert(ctx, idkit.NewV7()), context.Canceled)
	_, err = marks.Exists(ctx, idkit.NewV7())
	require.ErrorIs(t, err, context.Canceled)
}
