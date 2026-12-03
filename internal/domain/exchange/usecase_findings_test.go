package exchange_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/logtest"
)

var (
	agentCtx = func() context.Context {
		return identitytest.With(identity.Identity{UserID: "agent-1", Role: identity.RoleAdmin, Agent: true})
	}
	clinicFolder2 = exchange.Folder{Slug: "clinic", Access: "editable", Sync: "ok"}
	findingsFile  = []byte("context: 1\nmap: xpm:map:clinic\nfindings: []\n")
	mergedFile    = []byte("context: 1\nmap: xpm:map:clinic\nfindings:\n  - ref: xpm:point:clinic/3\n")
)

// auditFinding — находка смыслового аудита в базе.
func auditFinding(code, severity, state string) exchange.MapFinding {
	f := exchange.MapFinding{
		FindingKey: exchange.FindingKey{Code: code, Ref: "xpm:point:clinic/3"}, Audit: "xpm-audit", Lens: "point-cut",
		Severity: severity, Title: "t " + code, Risk: "r", Suggestion: "s", Evidence: "e", At: "2026-12-03T01:40:00+03:00",
		State: state, InFile: true,
	}
	if state != exchange.FindingOpen {
		f.Decided = &exchange.FindingDecision{By: "Аналитик", At: "2026-12-03T01:55:00Z", Why: "так"}
	}
	return f
}

// machineFinding — решение по машинной находке утилиты слоя.
func machineFinding(code, severity, state string) exchange.MapFinding {
	f := auditFinding(code, severity, state)
	f.Audit, f.Lens, f.Machine, f.Risk, f.Suggestion, f.Evidence = "xpm.py", "check", true, "—", "—", "xpm.py check: "+code
	return f
}

func auditItem(f exchange.MapFinding) exchange.FindingItem {
	return exchange.FindingItem{MapFinding: f, Kind: exchange.FindingAudit, Closing: exchange.ClosingAnswer}
}

func checkItem(f exchange.MapFinding) exchange.FindingItem {
	return closedBy(f, exchange.ClosingAnswer)
}

// closedBy — находка проверки в списке, которую закрывает closing.
func closedBy(f exchange.MapFinding, closing string) exchange.FindingItem {
	f.Risk, f.Suggestion, f.Evidence = "", "", ""
	return exchange.FindingItem{MapFinding: f, Kind: exchange.FindingCheck, Closing: closing}
}

// rules — реестр правил утилиты: у XPM-C06 признак act.
var rules = []exchange.Rule{{Code: "XPM-C06", Severity: "warning", Act: true}, {Code: "XPM-C02", Severity: "warning"}}

// storedCheck — итог проверки в базе на счётчике записей revision, без находок.
func storedCheck(revision int) *exchange.MapCheck {
	return &exchange.MapCheck{Revision: revision, CheckedAt: time.Date(2026, 12, 3, 1, 41, 7, 0, time.UTC), Items: []exchange.CheckItem{}}
}

// Список — «открыта», «править», потом «принята» и «ложная» вместе; внутри — по тяжести, решения по машинным находкам
// раньше аудита, дальше — порядок базы. open — сколько «открыта»; у находки проверки нет текстов аудита.
func TestListMapFindings(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	hint := auditFinding("XPM-A01", "подсказка", exchange.FindingOpen)
	warn := auditFinding("XPM-A02", "предупреждение", exchange.FindingOpen)
	errOpen := auditFinding("XPM-A03", "ошибка", exchange.FindingOpen)
	fixAudit := auditFinding("XPM-A04", "подсказка", exchange.FindingFix)
	fixMachine := machineFinding("XPM-C01", "ошибка", exchange.FindingFix)
	fixMachine.InFile, fixMachine.Decided.Why = false, ""
	accepted := auditFinding("XPM-A05", "предупреждение", exchange.FindingAccepted)
	falseMachine := machineFinding("XPM-C02", "предупреждение", exchange.FindingFalse)
	falseAudit := auditFinding("XPM-A06", "ошибка", exchange.FindingFalse)
	acted := machineFinding("XPM-C06", "предупреждение", exchange.FindingAccepted)
	runs := []exchange.FindingRun{{Audit: "xpm-audit", Lens: "point-cut", At: "2026-12-03T01:40:00+03:00"}}
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}, clinicFolder2}, nil).Once()
	m.findings.EXPECT().Check(mock.Anything, "p1", "clinic").Return(storedCheck(0), nil).Once()
	m.findings.EXPECT().List(mock.Anything, "p1", "clinic").Return(&exchange.MapFindings{
		Findings: []exchange.MapFinding{hint, accepted, warn, falseMachine, fixAudit, errOpen, falseAudit, fixMachine, acted},
		Runs:     runs,
	}, nil).Once()
	m.strategy.EXPECT().Rules(mock.Anything, "p1").Return(rules, nil).Once()

	view, err := uc.ListMapFindings(identitytest.Admin("a1"), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, &exchange.FindingsView{Open: 3, Check: storedCheck(0), Audits: runs, Findings: []exchange.FindingItem{
		auditItem(errOpen), auditItem(warn), auditItem(hint),
		closedBy(fixMachine, exchange.ClosingFix), auditItem(fixAudit),
		auditItem(falseAudit), checkItem(falseMachine), closedBy(acted, exchange.ClosingAct), auditItem(accepted),
	}}, view)
}

// Файлы карты писались после запомненной проверки и лежат так, как их записало приложение, — список проверяет их
// утилитой и запоминает итог на счётчике записей файлов: тяжесть словом канона, находка без адреса — о карте целиком,
// не о файле карты — с именем файла, ключ — у первой находки. Ошибки в карте — тоже итог. Находки проверки без ответа
// в базе — «открыта» со временем проверки: ошибку закрывает правка, правило с act — действие; находка с меткой в базе —
// из базы. Машинных находок нет — реестр правил не нужен.
func TestListMapFindings_Checks(t *testing.T) {
	t.Parallel()
	found := []exchange.Finding{
		{Code: "XPM-E01", Severity: "error", Message: "нет узла 9", File: "map.yaml", Ref: "xpm:point:clinic/9"},
		{Code: "XPM-C06", Severity: "warning", Message: "метка без действия", File: "map.yaml", Ref: "xpm:point:clinic/2"},
		{Code: "XPM-C02", Severity: "info", Message: "нет канала", File: "map.yaml", Ref: "xpm:point:clinic/5", Field: "channel"},
		{Code: "XPM-C02", Severity: "info", Message: "нет канала ещё раз", File: "map.yaml", Ref: "xpm:point:clinic/5", Field: "channel"},
		{Code: "CTX-C01", Severity: "warning", Message: "ветка без ответа", File: "map.comments.yaml"},
		{Code: "XPM-C03", Severity: "warning", Message: "длинное имя", File: "docs/xpm/clinic/map.yaml", Ref: "xpm:point:clinic/7"},
	}
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	want := exchange.MapCheck{Revision: 4, CheckedAt: at, Items: []exchange.CheckItem{
		{FindingKey: exchange.FindingKey{Code: "XPM-E01", Ref: "xpm:point:clinic/9"}, Severity: "ошибка", Title: "нет узла 9"},
		{FindingKey: exchange.FindingKey{Code: "XPM-C06", Ref: "xpm:point:clinic/2"}, Severity: "предупреждение", Title: "метка без действия"},
		{FindingKey: exchange.FindingKey{Code: "XPM-C02", Ref: "xpm:point:clinic/5", Field: "channel"}, Severity: "подсказка", Title: "нет канала"},
		{FindingKey: exchange.FindingKey{Code: "CTX-C01", Ref: "xpm:map:clinic"}, Severity: "предупреждение", Title: "map.comments.yaml · ветка без ответа"},
		{FindingKey: exchange.FindingKey{Code: "XPM-C03", Ref: "xpm:point:clinic/7"}, Severity: "предупреждение", Title: "длинное имя"},
	}}
	open := func(it exchange.CheckItem) exchange.MapFinding {
		return exchange.MapFinding{
			FindingKey: it.FindingKey, Audit: "xpm.py", Lens: "check", Severity: it.Severity, Title: it.Title,
			At: "2026-01-01T12:00:00Z", State: exchange.FindingOpen, Machine: true,
		}
	}
	mark := machineFinding("XPM-C03", "предупреждение", exchange.FindingFix)
	mark.Ref, mark.InFile = "xpm:point:clinic/7", false
	written := clinicFolder2
	written.WrittenRevision = 4
	for name, last := range map[string]*exchange.MapCheck{"never checked": nil, "checked before the write": storedCheck(3)} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{written}, nil).Once()
			m.findings.EXPECT().Check(mock.Anything, "p1", "clinic").Return(last, nil).Once()
			m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").Return(found, nil, exchange.ErrLayerCheckFailed).Once()
			m.findings.EXPECT().RecordCheck(mock.Anything, "p1", "clinic", want).Return(nil).Once()
			m.findings.EXPECT().List(mock.Anything, "p1", "clinic").Return(&exchange.MapFindings{
				Findings: []exchange.MapFinding{mark}, Runs: []exchange.FindingRun{},
			}, nil).Once()
			m.strategy.EXPECT().Rules(mock.Anything, "p1").Return(rules, nil).Once()

			view, err := uc.ListMapFindings(identitytest.Admin("a1"), "p1", "clinic")

			require.NoError(t, err)
			require.Equal(t, &exchange.FindingsView{Open: 4, Check: &want, Audits: []exchange.FindingRun{}, Findings: []exchange.FindingItem{
				closedBy(open(want.Items[0]), exchange.ClosingFix), closedBy(open(want.Items[1]), exchange.ClosingAct),
				closedBy(open(want.Items[3]), exchange.ClosingAnswer), closedBy(open(want.Items[2]), exchange.ClosingAnswer),
				checkItem(mark),
			}}, view)
		})
	}
	for name, folder := range map[string]exchange.Folder{
		"files are not newer": func() exchange.Folder { f := written; f.WrittenRevision = 3; return f }(),
		"files changed":       func() exchange.Folder { f := written; f.Sync = "changed"; return f }(),
		"files missing":       func() exchange.Folder { f := written; f.Sync = "missing"; return f }(),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{folder}, nil).Once()
			m.findings.EXPECT().Check(mock.Anything, "p1", "clinic").Return(storedCheck(3), nil).Once()
			m.findings.EXPECT().List(mock.Anything, "p1", "clinic").Return(&exchange.MapFindings{
				Findings: []exchange.MapFinding{auditFinding("XPM-A01", "подсказка", exchange.FindingOpen)}, Runs: []exchange.FindingRun{},
			}, nil).Once()

			view, err := uc.ListMapFindings(identitytest.Admin("a1"), "p1", "clinic")

			require.NoError(t, err)
			require.Equal(t, storedCheck(3), view.Check, "the kept check")
			require.Equal(t, 1, view.Open)
		})
	}
	t.Run("never checked and files changed", func(t *testing.T) {
		t.Parallel()
		changed := written
		changed.Sync = "changed"
		uc, m := newUC(t)
		m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{changed}, nil).Once()
		m.findings.EXPECT().Check(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
		m.findings.EXPECT().List(mock.Anything, "p1", "clinic").Return(&exchange.MapFindings{
			Findings: []exchange.MapFinding{}, Runs: []exchange.FindingRun{},
		}, nil).Once()

		view, err := uc.ListMapFindings(identitytest.Admin("a1"), "p1", "clinic")

		require.NoError(t, err)
		require.Equal(t, &exchange.FindingsView{Audits: []exchange.FindingRun{}, Findings: []exchange.FindingItem{}}, view)
	})
	t.Run("behind files are checked", func(t *testing.T) {
		t.Parallel()
		behind := written
		behind.Sync = "behind"
		uc, m := newUC(t)
		m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{behind}, nil).Once()
		m.findings.EXPECT().Check(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
		m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").Return(nil, nil, nil).Once()
		clean := exchange.MapCheck{Revision: 4, CheckedAt: at, Items: []exchange.CheckItem{}}
		m.findings.EXPECT().RecordCheck(mock.Anything, "p1", "clinic", clean).Return(nil).Once()
		m.findings.EXPECT().List(mock.Anything, "p1", "clinic").Return(&exchange.MapFindings{
			Findings: []exchange.MapFinding{}, Runs: []exchange.FindingRun{},
		}, nil).Once()

		view, err := uc.ListMapFindings(identitytest.Admin("a1"), "p1", "clinic")

		require.NoError(t, err)
		require.Equal(t, &exchange.FindingsView{Check: &clean, Audits: []exchange.FindingRun{}, Findings: []exchange.FindingItem{}}, view)
	})
}

func TestListMapFindings_Refused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	uc, _ := newUC(t)
	_, err := uc.ListMapFindings(identitytest.Client("c1"), "p1", "clinic")
	var forbidden *policy.ForbiddenError
	require.ErrorAs(t, err, &forbidden)

	uc, m := newUC(t)
	m.folders.EXPECT().List(mock.Anything, "p1").Return(nil, failure).Once()
	_, err = uc.ListMapFindings(identitytest.Admin("a1"), "p1", "clinic")
	require.ErrorIs(t, err, failure)

	uc, m = newUC(t)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}}, nil).Once()
	_, err = uc.ListMapFindings(identitytest.Admin("a1"), "p1", "clinic")
	require.ErrorIs(t, err, exchange.ErrMapNotFound)

	uc, m = newUC(t)
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder2}, nil).Once()
	m.findings.EXPECT().Check(mock.Anything, "p1", "clinic").Return(storedCheck(0), nil).Once()
	m.findings.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
	_, err = uc.ListMapFindings(identitytest.Admin("a1"), "p1", "clinic")
	require.ErrorIs(t, err, failure)

	for name, arrange := range map[string]func(m ucMocks){
		"stored check": func(m ucMocks) {
			m.findings.EXPECT().Check(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		},
		"utility": func(m ucMocks) {
			m.findings.EXPECT().Check(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
			m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").Return(nil, nil, failure).Once()
		},
		"record": func(m ucMocks) {
			m.findings.EXPECT().Check(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
			m.strategy.EXPECT().Check(mock.Anything, "p1", "clinic").Return(nil, nil, nil).Once()
			m.findings.EXPECT().RecordCheck(mock.Anything, "p1", "clinic", mock.Anything).Return(failure).Once()
		},
		"rules": func(m ucMocks) {
			m.findings.EXPECT().Check(mock.Anything, "p1", "clinic").Return(storedCheck(0), nil).Once()
			m.findings.EXPECT().List(mock.Anything, "p1", "clinic").Return(&exchange.MapFindings{
				Findings: []exchange.MapFinding{machineFinding("XPM-C02", "предупреждение", exchange.FindingFalse)},
			}, nil).Once()
			m.strategy.EXPECT().Rules(mock.Anything, "p1").Return(nil, failure).Once()
		},
	} {
		uc, m := newUC(t)
		m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder2}, nil).Once()
		arrange(m)
		_, err := uc.ListMapFindings(identitytest.Admin("a1"), "p1", "clinic")
		require.ErrorIs(t, err, failure, name)
	}
}

var (
	runKey   = exchange.FindingKey{Code: "XPM-A12", Ref: "xpm:point:clinic/3", Field: "name"}
	keptKey  = exchange.FindingKey{Code: "XPM-A05", Ref: "xpm:point:clinic/3"}
	takenKey = exchange.FindingKey{Code: "XPM-C02", Ref: "xpm:point:clinic/3"}
	auditRun = exchange.SyncFindingsInput{
		ProjectID: "p1", Slug: "clinic", Audit: "xpm-audit", Lenses: []string{"point-cut", "channels"}, At: "2026-12-03T01:40:00+03:00",
		Seen: &seen, Findings: []exchange.RunFinding{
			{FindingKey: runKey, Lens: "point-cut", Severity: "предупреждение", Title: "t", Risk: "r", Suggestion: "s", Evidence: "e"},
			{FindingKey: keptKey, Lens: "point-cut", Severity: "ошибка", Title: "t", Risk: "r", Suggestion: "s", Evidence: "e"},
			{FindingKey: takenKey, Lens: "point-cut", Severity: "ошибка", Title: "t", Risk: "r", Suggestion: "s", Evidence: "e"},
			{FindingKey: exchange.FindingKey{Code: "XPM-A30", Ref: "xpm:point:clinic/9"}, Lens: "channels", Severity: "ошибка", Title: "t", Risk: "r", Suggestion: "s", Evidence: "e"},
		},
	}
	runRuns = []exchange.FindingRun{
		{Audit: "xpm-audit", Lens: "point-cut", At: "2026-12-03T01:40:00+03:00"},
		{Audit: "xpm-audit", Lens: "channels", At: "2026-12-03T01:40:00+03:00"},
	}
	merged = &exchange.MergedFindings{
		File: mergedFile, Added: []exchange.FindingKey{runKey}, Updated: []exchange.FindingKey{}, Removed: []exchange.FindingKey{},
		Report: []exchange.FindingKey{}, Taken: []exchange.FindingKey{takenKey}, Neighbor: []exchange.FindingKey{},
		Lost: []exchange.FindingKey{},
	}
)

// arrangeMerge — прогон под замком папки: run.json, выгрузка базы и слияние помощником на снимке форка.
func arrangeMerge(m ucMocks) {
	m.findings.EXPECT().RunFile(auditRun).Return([]byte(`{"audit":"xpm-audit"}`), nil).Once()
	lock := m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(true, nil).Once()
	m.mapRead.EXPECT().Map(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(&exchange.Map{Source: baseSource}, nil).Once().NotBefore(lock)
	m.changes.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(baseChanges, nil).Once().NotBefore(lock)
	m.posts.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(nil, nil).Once().NotBefore(lock)
	m.findings.EXPECT().Export(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(findingsFile, nil).Once().NotBefore(lock)
	m.strategy.EXPECT().MergeFindings(mock.MatchedBy(pgkit.InTx), "p1", "clinic", baseSource, findingsFile, []byte(`{"audit":"xpm-audit"}`)).
		Return(merged, nil).Once()
}

// Прогон, который изменил записи файла: слияние помощником, итог — в базу с прогонами по лучам, ворота записи со
// выгрузкой до прогона, после — файлы карты; «принята» прогона — в kept, занятые и другие списки — как у помощника.
func TestSyncAuditFindings(t *testing.T) {
	t.Parallel()
	rec := logtest.Capture()
	uc, m := newLoggedUC(t, rec)
	arrangeMerge(m)
	accepted := auditFinding("XPM-A05", "ошибка", exchange.FindingAccepted)
	after := &exchange.MapFindings{Findings: []exchange.MapFinding{accepted, auditFinding("XPM-A12", "предупреждение", exchange.FindingOpen)}}
	sync := m.findings.EXPECT().Sync(mock.MatchedBy(pgkit.InTx), "p1", "clinic", mergedFile, runRuns).Return(after, true, nil).Once()
	m.folders.EXPECT().BeginWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic", &seen, exchange.MapExport{
		Source: baseSource, Changes: baseChanges, Findings: findingsFile,
	}).Return(nil, nil).Once().NotBefore(sync)
	write := m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(true, nil).Once().NotBefore(sync)
	m.mapRead.EXPECT().Map(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(&exchange.Map{Source: baseSource}, nil).Once().NotBefore(write)
	m.changes.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(baseChanges, nil).Once().NotBefore(write)
	m.posts.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(nil, nil).Once().NotBefore(write)
	m.findings.EXPECT().Export(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(mergedFile, nil).Once().NotBefore(write)
	m.folders.EXPECT().WriteFiles(mock.MatchedBy(pgkit.InTx), "p1", "clinic", exchange.MapExport{
		Source: baseSource, Changes: baseChanges, Findings: mergedFile,
	}, now).Return(true, nil).Once()

	got, err := uc.SyncAuditFindings(agentCtx(), auditRun)

	require.NoError(t, err)
	require.Equal(t, &exchange.FindingsSync{
		Added: merged.Added, Updated: merged.Updated, Removed: merged.Removed, Kept: []exchange.FindingItem{auditItem(accepted)},
		Lost: merged.Lost, Taken: merged.Taken, Neighbor: merged.Neighbor, Report: merged.Report,
	}, got)
	synced, ok := rec.Find(slog.LevelInfo, "audit findings synced")
	require.True(t, ok)
	require.Equal(t, []string{"p1", "clinic", "xpm-audit"}, []string{synced.Str("project_id"), synced.Str("map"), synced.Str("audit")})
}

// Тот же прогон ещё раз ничего не меняет: ни ворот записи, ни файлов; открытая находка прогона в kept не идёт.
func TestSyncAuditFindings_Unchanged(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	arrangeMerge(m)
	after := &exchange.MapFindings{Findings: []exchange.MapFinding{auditFinding("XPM-A05", "ошибка", exchange.FindingOpen)}}
	m.findings.EXPECT().Sync(mock.MatchedBy(pgkit.InTx), "p1", "clinic", mergedFile, runRuns).Return(after, false, nil).Once()

	got, err := uc.SyncAuditFindings(agentCtx(), auditRun)

	require.NoError(t, err)
	require.Equal(t, []exchange.FindingItem{}, got.Kept)
}

func TestSyncAuditFindings_Refused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	var forbidden *policy.ForbiddenError
	for name, ctx := range map[string]context.Context{
		"no identity": context.Background(),
		"a person":    identitytest.Admin("a1"),
		"an agent without admin": identitytest.With(identity.Identity{
			UserID: "agent-1", Role: identity.RoleClient, Agent: true,
		}),
	} {
		uc, _ := newUC(t)
		_, err := uc.SyncAuditFindings(ctx, auditRun)
		require.ErrorAs(t, err, &forbidden, name)
	}

	invalid := fmt.Errorf("%w: lenses: from 1 to 50", exchange.ErrFindingInvalid)
	rec := logtest.Capture()
	uc, m := newLoggedUC(t, rec)
	m.findings.EXPECT().RunFile(auditRun).Return(nil, invalid).Once()
	_, err := uc.SyncAuditFindings(agentCtx(), auditRun)
	require.ErrorIs(t, err, exchange.ErrFindingInvalid)
	refused, ok := rec.Find(slog.LevelWarn, "audit findings run refused")
	require.True(t, ok)
	require.Equal(t, invalid.Error(), refused.Str("reason"), "the reason of a refused run is in the log")

	for name, arrange := range map[string]func(m ucMocks){
		"lock": func(m ucMocks) {
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, failure).Once()
		},
		"export": func(m ucMocks) {
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(true, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		},
		"merge": func(m ucMocks) {
			arrangeExport(m)
			m.strategy.EXPECT().MergeFindings(mock.Anything, "p1", "clinic", baseSource, findingsFile, mock.Anything).Return(nil, failure).Once()
		},
		"sync": func(m ucMocks) {
			arrangeExport(m)
			m.strategy.EXPECT().MergeFindings(mock.Anything, "p1", "clinic", baseSource, findingsFile, mock.Anything).Return(merged, nil).Once()
			m.findings.EXPECT().Sync(mock.Anything, "p1", "clinic", mergedFile, runRuns).Return(nil, false, failure).Once()
		},
		"gate": func(m ucMocks) {
			arrangeExport(m)
			m.strategy.EXPECT().MergeFindings(mock.Anything, "p1", "clinic", baseSource, findingsFile, mock.Anything).Return(merged, nil).Once()
			m.findings.EXPECT().Sync(mock.Anything, "p1", "clinic", mergedFile, runRuns).Return(&exchange.MapFindings{}, true, nil).Once()
			m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, mock.Anything).Return(nil, failure).Once()
		},
	} {
		uc, m := newUC(t)
		m.findings.EXPECT().RunFile(auditRun).Return([]byte("{}"), nil).Once()
		arrange(m)
		_, err := uc.SyncAuditFindings(agentCtx(), auditRun)
		require.ErrorIs(t, err, failure, name)
	}
}

// arrangeExport — замок папки и выгрузка базы с файлом находок.
func arrangeExport(m ucMocks) {
	m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(true, nil).Once()
	m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(&exchange.Map{Source: baseSource}, nil).Once()
	m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return(baseChanges, nil).Once()
	m.posts.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
	m.findings.EXPECT().Export(mock.Anything, "p1", "clinic").Return(findingsFile, nil).Once()
}

var answerIn = exchange.AnswerFindingInput{
	ProjectID: "p1", Slug: "clinic", FindingKey: runKey, Answer: exchange.FindingAccepted, Why: "Так назвал владелец", Seen: &seen,
}

// Ответ человека с подписью учётной записи и временем часов: изменил находку — ворота записи со выгрузкой до ответа и
// файлы карты после; ответ — находка, как в списке.
func TestAnswerFinding(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	answered := auditFinding("XPM-A12", "предупреждение", exchange.FindingAccepted)
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	m.strategy.EXPECT().Rules(mock.Anything, "p1").Return(rules, nil).Once()
	arrangeExport(m)
	answer := m.findings.EXPECT().Answer(mock.MatchedBy(pgkit.InTx), answerIn, "Аналитик", "2026-01-01T12:00:00Z", []string{"XPM-C06"}).
		Return(&answered, true, nil).Once()
	m.folders.EXPECT().BeginWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic", &seen, exchange.MapExport{
		Source: baseSource, Changes: baseChanges, Findings: findingsFile,
	}).Return(nil, nil).Once().NotBefore(answer)
	m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(false, nil).Once().NotBefore(answer)

	got, err := uc.AnswerFinding(identitytest.Admin("a1"), answerIn)

	require.NoError(t, err)
	require.Equal(t, auditItem(answered), *got)
}

// Агент пишет ответ со слов человека — подпись «агент»; тот же ответ ничего не меняет: ни ворот, ни файлов. Находка
// правила с признаком act в ответе — с тем, чем она закрывается.
func TestAnswerFinding_AgentUnchanged(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	decided := machineFinding("XPM-C06", "предупреждение", exchange.FindingOpen)
	m.strategy.EXPECT().Rules(mock.Anything, "p1").Return(rules, nil).Once()
	arrangeExport(m)
	m.findings.EXPECT().Answer(mock.MatchedBy(pgkit.InTx), answerIn, "агент", "2026-01-01T12:00:00Z", []string{"XPM-C06"}).
		Return(&decided, false, nil).Once()

	got, err := uc.AnswerFinding(agentCtx(), answerIn)

	require.NoError(t, err)
	require.Equal(t, closedBy(decided, exchange.ClosingAct), *got)
}

func TestAnswerFinding_Refused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	var forbidden *policy.ForbiddenError
	for name, ctx := range map[string]context.Context{"no identity": context.Background(), "a client": identitytest.Client("c1")} {
		uc, _ := newUC(t)
		_, err := uc.AnswerFinding(ctx, answerIn)
		require.ErrorAs(t, err, &forbidden, name)
	}
	uc, m := newUC(t)
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("", exchange.ErrNoSignature).Once()
	_, err := uc.AnswerFinding(identitytest.Admin("a1"), answerIn)
	require.ErrorIs(t, err, exchange.ErrNoSignature)
	uc, m = newUC(t)
	m.strategy.EXPECT().Rules(mock.Anything, "p1").Return(nil, exchange.ErrLayerUtilityFailed).Once()
	_, err = uc.AnswerFinding(agentCtx(), answerIn)
	require.ErrorIs(t, err, exchange.ErrLayerUtilityFailed, "the registry of rules is needed to answer")

	for name, arrange := range map[string]func(m ucMocks){
		"lock": func(m ucMocks) {
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, failure).Once()
		},
		"export": func(m ucMocks) {
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(true, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		},
		"answer": func(m ucMocks) {
			arrangeExport(m)
			m.findings.EXPECT().Answer(mock.Anything, answerIn, "агент", mock.Anything, []string{"XPM-C06"}).Return(nil, false, failure).Once()
		},
		"gate": func(m ucMocks) {
			arrangeExport(m)
			f := auditFinding("XPM-A12", "предупреждение", exchange.FindingAccepted)
			m.findings.EXPECT().Answer(mock.Anything, answerIn, "агент", mock.Anything, []string{"XPM-C06"}).Return(&f, true, nil).Once()
			m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, mock.Anything).Return(nil, failure).Once()
		},
	} {
		uc, m := newUC(t)
		m.strategy.EXPECT().Rules(mock.Anything, "p1").Return(rules, nil).Once()
		arrange(m)
		_, err := uc.AnswerFinding(agentCtx(), answerIn)
		require.ErrorIs(t, err, failure, name)
	}
}

// withFindingsFile — папка карты с файлом находок findings.
func withFindingsFile(findings exchange.BrowseFile) *exchange.FolderFiles {
	return &exchange.FolderFiles{Folder: clinicFolder2, Files: []exchange.BrowseFile{
		{DiskFile: exchange.DiskFile{File: exchange.File{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}}, Tracked: true},
		findings,
	}}
}

func findingsOnDisk(edit func(f *exchange.BrowseFile)) exchange.BrowseFile {
	f := exchange.BrowseFile{DiskFile: exchange.DiskFile{File: exchange.File{Name: "docs/xpm/clinic/map.findings.yaml", Data: findingsFile}}, Tracked: true}
	edit(&f)
	return f
}

// Переход при старте: находки берутся из файла только у карты, у которой в базе их ещё нет, а файл лежит, прочитан и
// не менялся против отпечатка папки; отказ карты — в лог, остальные идут; затем — запись отставших карт.
func TestWriteBehindMaps_AdoptsFindings(t *testing.T) {
	t.Parallel()
	rec := logtest.Capture()
	uc, m := newLoggedUC(t, rec)
	failure := errors.New("db down")
	keys := []exchange.FolderKey{}
	for _, slug := range []string{"clinic", "taken", "locked", "absent", "unreadable", "untracked", "changed", "gone", "invalid", "unsaved"} {
		keys = append(keys, exchange.FolderKey{ProjectID: "p1", Slug: slug})
	}
	m.folders.EXPECT().WithFindings(mock.Anything).Return(keys, nil).Once()
	untouched := func(slug string, yes bool) {
		lock := m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", slug).Return(false, nil).Once()
		m.findings.EXPECT().Untouched(mock.MatchedBy(pgkit.InTx), "p1", slug).Return(yes, nil).Once().NotBefore(lock)
	}
	saved := 0
	untouched("clinic", true)
	m.folders.EXPECT().Browse(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(withFindingsFile(findingsOnDisk(func(*exchange.BrowseFile) {})), nil).Once()
	m.findings.EXPECT().PrepareFindings(mock.MatchedBy(pgkit.InTx), "p1", "clinic", findingsFile).Return(saveIn(t, &saved), nil).Once()
	untouched("taken", false)
	m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "locked").Return(false, failure).Once()
	for slug, edit := range map[string]func(f *exchange.BrowseFile){
		"absent":     func(f *exchange.BrowseFile) { f.Absent, f.Data = true, nil },
		"unreadable": func(f *exchange.BrowseFile) { f.Unreadable = true },
		"untracked":  func(f *exchange.BrowseFile) { f.Tracked = false },
		"changed":    func(f *exchange.BrowseFile) { f.Changed = true },
	} {
		untouched(slug, true)
		m.folders.EXPECT().Browse(mock.MatchedBy(pgkit.InTx), "p1", slug).Return(withFindingsFile(findingsOnDisk(edit)), nil).Once()
	}
	untouched("gone", true)
	m.folders.EXPECT().Browse(mock.MatchedBy(pgkit.InTx), "p1", "gone").Return(&exchange.FolderFiles{Folder: clinicFolder2}, nil).Once()
	untouched("invalid", true)
	m.folders.EXPECT().Browse(mock.MatchedBy(pgkit.InTx), "p1", "invalid").Return(withFindingsFile(findingsOnDisk(func(*exchange.BrowseFile) {})), nil).Once()
	m.findings.EXPECT().PrepareFindings(mock.MatchedBy(pgkit.InTx), "p1", "invalid", findingsFile).Return(nil, exchange.ErrInvalidMapFiles).Once()
	untouched("unsaved", true)
	m.folders.EXPECT().Browse(mock.MatchedBy(pgkit.InTx), "p1", "unsaved").Return(withFindingsFile(findingsOnDisk(func(*exchange.BrowseFile) {})), nil).Once()
	m.findings.EXPECT().PrepareFindings(mock.MatchedBy(pgkit.InTx), "p1", "unsaved", findingsFile).
		Return(func(context.Context) error { return failure }, nil).Once()
	m.folders.EXPECT().Behind(mock.Anything).Return([]exchange.FolderKey{}, nil).Once()

	require.NoError(t, uc.WriteBehindMaps(context.Background()))

	require.Equal(t, 1, saved)
	var taken, refused []string
	for _, e := range rec.Entries() {
		switch {
		case e.Level == slog.LevelInfo && e.Msg == "map findings taken from the file":
			taken = append(taken, e.Str("map"))
		case e.Level == slog.LevelWarn && e.Msg == "map findings not taken from the file":
			refused = append(refused, e.Str("map"))
		}
	}
	require.Equal(t, []string{"clinic"}, taken)
	require.Equal(t, []string{"locked", "invalid", "unsaved"}, refused)
}

// Без папок с файлом находок переход ничего не делает; сбой перечня — отказ таймера.
func TestWriteBehindMaps_AdoptFails(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	uc, m := newUC(t)
	m.folders.EXPECT().WithFindings(mock.Anything).Return(nil, failure).Once()
	require.ErrorIs(t, uc.WriteBehindMaps(context.Background()), failure)

	uc, m = newUC(t)
	m.folders.EXPECT().WithFindings(mock.Anything).Return([]exchange.FolderKey{{ProjectID: "p1", Slug: "clinic"}}, nil).Once()
	m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
	m.findings.EXPECT().Untouched(mock.Anything, "p1", "clinic").Return(false, failure).Once()
	m.folders.EXPECT().Behind(mock.Anything).Return([]exchange.FolderKey{}, nil).Once()
	require.NoError(t, uc.WriteBehindMaps(context.Background()))

	uc, m = newUC(t)
	m.folders.EXPECT().WithFindings(mock.Anything).Return([]exchange.FolderKey{{ProjectID: "p1", Slug: "clinic"}}, nil).Once()
	m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
	m.findings.EXPECT().Untouched(mock.Anything, "p1", "clinic").Return(true, nil).Once()
	m.folders.EXPECT().Browse(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
	m.folders.EXPECT().Behind(mock.Anything).Return([]exchange.FolderKey{}, nil).Once()
	require.NoError(t, uc.WriteBehindMaps(context.Background()))
}

// Перезапись пишет и файл находок: совпал с выгрузкой базы — уже такой, другой — заменится; записей в базе нет — файл
// уходит, его содержимое пропадёт, а нет и файла — уже такой.
func TestOverwriteMapFiles_PreviewFindings(t *testing.T) {
	t.Parallel()
	const name = "docs/xpm/clinic/map.findings.yaml"
	cases := []struct {
		name  string
		base  []byte
		disk  exchange.File
		state string
	}{
		{"same as the base", findingsFile, exchange.File{Name: name, Data: findingsFile}, exchange.FileSame},
		{"other than the base", findingsFile, exchange.File{Name: name, Data: mergedFile}, exchange.FileReplace},
		{"none in the base, a file on disk", nil, exchange.File{Name: name, Data: findingsFile}, exchange.FileReplace},
		{"none in the base, none on disk", nil, exchange.File{Name: name, Absent: true}, exchange.FileSame},
		{"in the base, none on disk", findingsFile, exchange.File{Name: name, Absent: true}, exchange.FileCreate},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(&exchange.Map{Source: baseSource}, nil).Once()
			m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
			m.posts.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
			m.findings.EXPECT().Export(mock.Anything, "p1", "clinic").Return(tc.base, nil).Once()
			m.folders.EXPECT().Files(mock.Anything, "p1", "clinic").Return([]exchange.DiskFile{
				{File: exchange.File{Name: "docs/xpm/clinic/map.yaml", Data: baseSource}}, {File: tc.disk},
			}, nil).Once()

			got, err := uc.OverwriteMapFiles(identitytest.Admin("a1"), exchange.OverwriteMapFilesInput{ProjectID: "p1", Slug: "clinic"})

			require.NoError(t, err)
			require.Equal(t, []string{exchange.FileSame, tc.state}, []string{got.Files[0].State, got.Files[1].State})
			require.Equal(t, tc.state == exchange.FileReplace, slices.Contains(got.Replaced, name))
		})
	}
}
