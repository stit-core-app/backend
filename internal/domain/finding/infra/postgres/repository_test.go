//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/finding"
	findingpg "git.stit.tech/stit-core-app/backend/internal/domain/finding/infra/postgres"
	"git.stit.tech/stit-core-app/backend/internal/testkit/repopath"
	sessionpg "git.stit.tech/stit-core/golibinfra/authnkit/session/pgstore"
	"git.stit.tech/stit-core/golibinfra/testkit"
)

const unknownProject = "00000000-0000-0000-0000-000000000000"

func audited(code, state string, decided *finding.Decision) finding.Finding {
	return finding.Finding{
		Key: finding.Key{Code: code, Ref: "xpm:point:clinic/3", Field: "name"}, Audit: "xpm-audit", Lens: "point-cut",
		Severity: finding.SeverityWarning, Title: "Точка названа действием", Risk: "Клиент не узнает шаг",
		Suggestion: "Назовите точку словами клиента", Evidence: "point 3", At: "2026-12-03T01:40:00+03:00", State: state,
		Decided: decided, InFile: true,
	}
}

func TestRepository(t *testing.T) {
	t.Parallel()
	// Миграции приложения ссылаются на таблицу сессий кита (0009_agent_sessions): источник кита — раньше.
	pg := testkit.StartPostgres(t, testkit.WithMigrations(sessionpg.Migrations), testkit.WithMigrationsDir(repopath.Migrations()))
	repo := findingpg.NewRepository(pg.DB(t))
	ctx := context.Background()
	var projectID string
	require.NoError(t, pg.DB(t).QueryRow(ctx,
		`INSERT INTO projects (org, name, strategy) VALUES ('acme', 'Акме', '/projects/acme') RETURNING id::text`).Scan(&projectID))
	canceled, cancel := context.WithCancel(ctx)
	cancel()

	open := audited("XPM-A12", finding.StateOpen, nil)
	fix := audited("XPM-A03", finding.StateFix, &finding.Decision{By: "Аналитик", At: "2026-12-03T01:56:00Z"})
	fix.Field = ""
	decided := finding.Finding{
		Key: finding.Key{Code: "XPM-C02", Ref: "xpm:point:clinic/5"}, Audit: finding.UtilityAudit, Lens: finding.CheckLens,
		Severity: finding.SeverityError, Title: "XPM-C02 point 5: нет канала", Risk: "—", Suggestion: "—",
		Evidence: "xpm.py check: XPM-C02", At: "2026-12-03T01:41:07Z", State: finding.StateAccepted,
		Decided: &finding.Decision{By: "Аналитик", At: "2026-12-03T01:55:00Z", Why: "Канал — в соседней карте"}, InFile: true,
	}
	mark := decided
	mark.Code, mark.State, mark.Decided, mark.InFile = "XPM-C03", finding.StateFix, &finding.Decision{By: "агент", At: "2026-12-03T02:00:00Z"}, false

	t.Run("a new map is untouched and has nothing", func(t *testing.T) {
		untouched, err := repo.Untouched(ctx, projectID, "clinic")
		require.NoError(t, err)
		require.True(t, untouched)
		got, err := repo.List(ctx, projectID, "clinic")
		require.NoError(t, err)
		require.Equal(t, &finding.MapFindings{Findings: []finding.Finding{}, Runs: []finding.Run{}}, got)
	})

	t.Run("replace keeps the order of the file, marks go after the records", func(t *testing.T) {
		require.NoError(t, repo.Replace(ctx, projectID, "clinic", []finding.Finding{mark, open, decided, fix}))
		got, err := repo.List(ctx, projectID, "clinic")
		require.NoError(t, err)
		require.Equal(t, []finding.Finding{open, decided, fix, mark}, got.Findings)
		untouched, err := repo.Untouched(ctx, projectID, "clinic")
		require.NoError(t, err)
		require.False(t, untouched)

		require.NoError(t, repo.Replace(ctx, projectID, "clinic", []finding.Finding{decided}))
		got, err = repo.List(ctx, projectID, "clinic")
		require.NoError(t, err)
		require.Equal(t, []finding.Finding{decided}, got.Findings, "the records before the replacement go")
		other, err := repo.List(ctx, projectID, "other")
		require.NoError(t, err)
		require.Empty(t, other.Findings, "findings belong to their map")
	})

	t.Run("update writes the answer of the finding by its key", func(t *testing.T) {
		twin := open
		twin.Ref = "xpm:point:clinic/4"
		require.NoError(t, repo.Replace(ctx, projectID, "clinic", []finding.Finding{open, twin, decided}))
		answered := open
		answered.State, answered.Decided = finding.StateFalse, &finding.Decision{By: "Аналитик", At: "2026-12-03T02:10:00Z", Why: "Так задумано"}
		require.NoError(t, repo.Update(ctx, projectID, "clinic", answered))
		marked := decided
		marked.State, marked.Decided, marked.InFile = finding.StateFix, &finding.Decision{By: "Аналитик", At: "2026-12-03T02:11:00Z"}, false
		require.NoError(t, repo.Update(ctx, projectID, "clinic", marked))
		got, err := repo.List(ctx, projectID, "clinic")
		require.NoError(t, err)
		require.Equal(t, []finding.Finding{answered, twin, marked}, got.Findings, "the same rule at another element keeps its state")

		reopened := answered
		reopened.State, reopened.Decided = finding.StateOpen, nil
		require.NoError(t, repo.Update(ctx, projectID, "clinic", reopened))
		got, err = repo.List(ctx, projectID, "clinic")
		require.NoError(t, err)
		require.Equal(t, reopened, got.Findings[0], "the answer is taken off")

		missing := open
		missing.Field = "other"
		require.ErrorIs(t, repo.Update(ctx, projectID, "clinic", missing), finding.ErrNotFound)
		require.ErrorIs(t, repo.Update(ctx, projectID, "other", open), finding.ErrNotFound)
	})

	t.Run("delete takes the finding off by its key", func(t *testing.T) {
		require.NoError(t, repo.Replace(ctx, projectID, "clinic", []finding.Finding{open, decided}))
		require.NoError(t, repo.Delete(ctx, projectID, "clinic", decided.Key))
		require.NoError(t, repo.Delete(ctx, projectID, "clinic", finding.Key{Code: "XPM-A99", Ref: "x"}), "no such finding is no failure")
		got, err := repo.List(ctx, projectID, "clinic")
		require.NoError(t, err)
		require.Equal(t, []finding.Finding{open}, got.Findings)
	})

	t.Run("append puts the finding after the last one, a mark after the records", func(t *testing.T) {
		require.NoError(t, repo.Replace(ctx, projectID, "append", []finding.Finding{open}))
		require.NoError(t, repo.Append(ctx, projectID, "append", mark))
		require.NoError(t, repo.Append(ctx, projectID, "append", decided))
		got, err := repo.List(ctx, projectID, "append")
		require.NoError(t, err)
		require.Equal(t, []finding.Finding{open, decided, mark}, got.Findings)
		require.NoError(t, repo.Append(ctx, projectID, "empty", fix))
		got, err = repo.List(ctx, projectID, "empty")
		require.NoError(t, err)
		require.Equal(t, []finding.Finding{fix}, got.Findings, "the first finding of a map")
	})

	t.Run("a check is kept only when its revision is ahead, with its findings in order", func(t *testing.T) {
		got, err := repo.Check(ctx, projectID, "checked")
		require.NoError(t, err)
		require.Nil(t, got, "no check yet")
		at := time.Date(2026, 12, 3, 1, 41, 7, 0, time.UTC)
		first := finding.Check{Revision: 0, CheckedAt: at, Items: []finding.CheckItem{
			{Key: finding.Key{Code: "XPM-C02", Ref: "xpm:point:clinic/5", Field: "name"}, Severity: finding.SeverityWarning, Title: "нет канала"},
			{Key: finding.Key{Code: "XPM-E01", Ref: "xpm:map:clinic"}, Severity: finding.SeverityError, Title: "нет узла 9"},
		}}
		newer, err := repo.PutCheck(ctx, projectID, "checked", first)
		require.NoError(t, err)
		require.True(t, newer)
		got, err = repo.Check(ctx, projectID, "checked")
		require.NoError(t, err)
		require.Equal(t, &first, got, "the time of the check in UTC")

		same := finding.Check{Revision: 0, CheckedAt: at.Add(time.Hour), Items: []finding.CheckItem{}}
		newer, err = repo.PutCheck(ctx, projectID, "checked", same)
		require.NoError(t, err)
		require.False(t, newer, "the same revision keeps the check")
		next := finding.Check{Revision: 2, CheckedAt: at.Add(time.Hour), Items: []finding.CheckItem{}}
		newer, err = repo.PutCheck(ctx, projectID, "checked", next)
		require.NoError(t, err)
		require.True(t, newer)
		got, err = repo.Check(ctx, projectID, "checked")
		require.NoError(t, err)
		require.Equal(t, 2, got.Revision)
		require.Empty(t, got.Items)

		require.NoError(t, repo.DeleteCheck(ctx, projectID, "checked"))
		got, err = repo.Check(ctx, projectID, "checked")
		require.NoError(t, err)
		require.Nil(t, got, "the check is forgotten")
	})

	t.Run("runs of the same audit and lens take the new time, replace drops the rest", func(t *testing.T) {
		require.NoError(t, repo.PutRuns(ctx, projectID, "runs", []finding.Run{
			{Audit: "xpm-audit", Lens: "point-cut", At: "2026-12-03T01:00:00Z"}, {Audit: "xpm-audit", Lens: "channels", At: "2026-12-03T01:00:00Z"},
		}))
		untouched, err := repo.Untouched(ctx, projectID, "runs")
		require.NoError(t, err)
		require.False(t, untouched, "a run without findings is a touch")
		require.NoError(t, repo.PutRuns(ctx, projectID, "runs", []finding.Run{{Audit: "xpm-audit", Lens: "point-cut", At: "2026-12-03T02:00:00+03:00"}}))
		got, err := repo.List(ctx, projectID, "runs")
		require.NoError(t, err)
		require.Equal(t, []finding.Run{
			{Audit: "xpm-audit", Lens: "channels", At: "2026-12-03T01:00:00Z"}, {Audit: "xpm-audit", Lens: "point-cut", At: "2026-12-03T02:00:00+03:00"},
		}, got.Runs)

		require.NoError(t, repo.ReplaceRuns(ctx, projectID, "runs", []finding.Run{{Audit: "cross-audit", Lens: "links", At: "2026-12-03T03:00:00Z"}}))
		got, err = repo.List(ctx, projectID, "runs")
		require.NoError(t, err)
		require.Equal(t, []finding.Run{{Audit: "cross-audit", Lens: "links", At: "2026-12-03T03:00:00Z"}}, got.Runs)
	})

	t.Run("a broken or unknown project id is no project", func(t *testing.T) {
		got, err := repo.List(ctx, "not-a-uuid", "clinic")
		require.NoError(t, err)
		require.Equal(t, &finding.MapFindings{Findings: []finding.Finding{}, Runs: []finding.Run{}}, got)
		untouched, err := repo.Untouched(ctx, "not-a-uuid", "clinic")
		require.NoError(t, err)
		require.True(t, untouched)
		for _, id := range []string{"not-a-uuid", unknownProject} {
			require.ErrorIs(t, repo.Replace(ctx, id, "clinic", []finding.Finding{open}), finding.ErrNotFound, "project %q", id)
			require.ErrorIs(t, repo.Update(ctx, id, "clinic", open), finding.ErrNotFound, "project %q", id)
			require.ErrorIs(t, repo.PutRuns(ctx, id, "clinic", []finding.Run{{Audit: "xpm-audit", Lens: "point-cut", At: "x"}}), finding.ErrNotFound, "project %q", id)
			require.ErrorIs(t, repo.ReplaceRuns(ctx, id, "clinic", []finding.Run{{Audit: "xpm-audit", Lens: "point-cut", At: "x"}}), finding.ErrNotFound, "project %q", id)
		}
		require.ErrorIs(t, repo.Delete(ctx, "not-a-uuid", "clinic", open.Key), finding.ErrNotFound)
		for _, id := range []string{"not-a-uuid", unknownProject} {
			require.ErrorIs(t, repo.Append(ctx, id, "clinic", open), finding.ErrNotFound, "project %q", id)
			_, err := repo.PutCheck(ctx, id, "clinic", finding.Check{CheckedAt: time.Now()})
			require.ErrorIs(t, err, finding.ErrNotFound, "project %q", id)
		}
		check, err := repo.Check(ctx, "not-a-uuid", "clinic")
		require.NoError(t, err)
		require.Nil(t, check)
		require.NoError(t, repo.DeleteCheck(ctx, "not-a-uuid", "clinic"))
	})

	t.Run("a database failure is an error with its cause, not a domain sentinel", func(t *testing.T) {
		_, err := repo.List(canceled, projectID, "clinic")
		require.ErrorContains(t, err, "finding repo: list")
		for name, err := range map[string]error{
			"replace":      repo.Replace(canceled, projectID, "clinic", []finding.Finding{open}),
			"update":       repo.Update(canceled, projectID, "clinic", open),
			"delete":       repo.Delete(canceled, projectID, "clinic", open.Key),
			"put runs":     repo.PutRuns(canceled, projectID, "clinic", []finding.Run{{Audit: "xpm-audit", Lens: "point-cut", At: "x"}}),
			"replace runs": repo.ReplaceRuns(canceled, projectID, "clinic", nil),
			"append":       repo.Append(canceled, projectID, "clinic", open),
			"delete check": repo.DeleteCheck(canceled, projectID, "clinic"),
		} {
			require.ErrorContains(t, err, "finding repo: "+name)
			require.NotErrorIs(t, err, finding.ErrNotFound, name)
		}
		_, err = repo.Untouched(canceled, projectID, "clinic")
		require.ErrorContains(t, err, "finding repo: untouched")
		_, err = repo.Check(canceled, projectID, "clinic")
		require.ErrorContains(t, err, "finding repo: check")
		_, err = repo.PutCheck(canceled, projectID, "clinic", finding.Check{CheckedAt: time.Now()})
		require.ErrorContains(t, err, "finding repo: put check")
		require.NotErrorIs(t, err, finding.ErrNotFound)
	})
}
