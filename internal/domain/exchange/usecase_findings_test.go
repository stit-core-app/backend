package exchange_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"testing"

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
	f.Risk, f.Suggestion, f.Evidence = "", "", ""
	return exchange.FindingItem{MapFinding: f, Kind: exchange.FindingCheck, Closing: exchange.ClosingAnswer}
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
	runs := []exchange.FindingRun{{Audit: "xpm-audit", Lens: "point-cut", At: "2026-12-03T01:40:00+03:00"}}
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}, clinicFolder2}, nil).Once()
	m.findings.EXPECT().List(mock.Anything, "p1", "clinic").Return(&exchange.MapFindings{
		Findings: []exchange.MapFinding{hint, accepted, warn, falseMachine, fixAudit, errOpen, falseAudit, fixMachine},
		Runs:     runs,
	}, nil).Once()

	view, err := uc.ListMapFindings(identitytest.Admin("a1"), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, &exchange.FindingsView{Open: 3, Audits: runs, Findings: []exchange.FindingItem{
		auditItem(errOpen), auditItem(warn), auditItem(hint),
		checkItem(fixMachine), auditItem(fixAudit),
		auditItem(falseAudit), checkItem(falseMachine), auditItem(accepted),
	}}, view)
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
	m.findings.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
	_, err = uc.ListMapFindings(identitytest.Admin("a1"), "p1", "clinic")
	require.ErrorIs(t, err, failure)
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
	arrangeExport(m)
	answer := m.findings.EXPECT().Answer(mock.MatchedBy(pgkit.InTx), answerIn, "Аналитик", "2026-01-01T12:00:00Z").Return(&answered, true, nil).Once()
	m.folders.EXPECT().BeginWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic", &seen, exchange.MapExport{
		Source: baseSource, Changes: baseChanges, Findings: findingsFile,
	}).Return(nil, nil).Once().NotBefore(answer)
	m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(false, nil).Once().NotBefore(answer)

	got, err := uc.AnswerFinding(identitytest.Admin("a1"), answerIn)

	require.NoError(t, err)
	require.Equal(t, auditItem(answered), *got)
}

// Агент пишет ответ со слов человека — подпись «агент»; тот же ответ ничего не меняет: ни ворот, ни файлов.
func TestAnswerFinding_AgentUnchanged(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	decided := machineFinding("XPM-C02", "предупреждение", exchange.FindingFalse)
	arrangeExport(m)
	m.findings.EXPECT().Answer(mock.MatchedBy(pgkit.InTx), answerIn, "агент", "2026-01-01T12:00:00Z").Return(&decided, false, nil).Once()

	got, err := uc.AnswerFinding(agentCtx(), answerIn)

	require.NoError(t, err)
	require.Equal(t, checkItem(decided), *got)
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
			m.findings.EXPECT().Answer(mock.Anything, answerIn, "агент", mock.Anything).Return(nil, false, failure).Once()
		},
		"gate": func(m ucMocks) {
			arrangeExport(m)
			f := auditFinding("XPM-A12", "предупреждение", exchange.FindingAccepted)
			m.findings.EXPECT().Answer(mock.Anything, answerIn, "агент", mock.Anything).Return(&f, true, nil).Once()
			m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, mock.Anything).Return(nil, failure).Once()
		},
	} {
		uc, m := newUC(t)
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
