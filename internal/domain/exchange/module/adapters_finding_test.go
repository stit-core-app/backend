package module

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/finding"
	findingmocks "git.stit.tech/stit-core-app/backend/internal/domain/finding/mocks"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/pgtest"
)

type findingPorts struct {
	repo  *findingmocks.MockFindingRepository
	codec *findingmocks.MockFindingsCodec
}

func newFindingPorts(t *testing.T) (*findingsAdapter, findingPorts) {
	t.Helper()
	m := findingPorts{findingmocks.NewMockFindingRepository(t), findingmocks.NewMockFindingsCodec(t)}
	return newFindingsAdapter(finding.NewTrusted(finding.TrustedDeps{Findings: m.repo, Codec: m.codec, Tx: pgtest.Identity{}})), m
}

const findingAt = "2026-12-03T01:40:00+03:00"

var (
	auditRecord = finding.Finding{
		Key: finding.Key{Code: "XPM-A12", Ref: "xpm:point:clinic/3", Field: "name"}, Audit: "xpm-audit", Lens: "point-cut",
		Severity: finding.SeverityWarning, Title: "t", Risk: "r", Suggestion: "s", Evidence: "e", At: findingAt,
		State: finding.StateAccepted, Decided: &finding.Decision{By: "Аналитик", At: "2026-12-03T01:55:00Z", Why: "так"}, InFile: true,
	}
	machineMark = finding.Finding{
		Key: finding.Key{Code: "XPM-C02", Ref: "xpm:point:clinic/5"}, Audit: finding.UtilityAudit, Lens: finding.CheckLens,
		Severity: finding.SeverityError, Title: "XPM-C02 point 5", Risk: "—", Suggestion: "—", Evidence: "xpm.py check: XPM-C02",
		At: "2026-12-03T01:41:07Z", State: finding.StateFix, Decided: &finding.Decision{By: "агент", At: "2026-12-03T02:00:00Z"},
	}
	auditView = exchange.MapFinding{
		FindingKey: exchange.FindingKey{Code: "XPM-A12", Ref: "xpm:point:clinic/3", Field: "name"}, Audit: "xpm-audit", Lens: "point-cut",
		Severity: finding.SeverityWarning, Title: "t", Risk: "r", Suggestion: "s", Evidence: "e", At: findingAt,
		State: finding.StateAccepted, Decided: &exchange.FindingDecision{By: "Аналитик", At: "2026-12-03T01:55:00Z", Why: "так"}, InFile: true,
	}
	machineView = exchange.MapFinding{
		FindingKey: exchange.FindingKey{Code: "XPM-C02", Ref: "xpm:point:clinic/5"}, Audit: finding.UtilityAudit, Lens: finding.CheckLens,
		Severity: finding.SeverityError, Title: "XPM-C02 point 5", Risk: "—", Suggestion: "—", Evidence: "xpm.py check: XPM-C02",
		At: "2026-12-03T01:41:07Z", State: finding.StateFix, Decided: &exchange.FindingDecision{By: "агент", At: "2026-12-03T02:00:00Z"},
		Machine: true,
	}
)

// Находки и прогоны finding — в типах exchange: ответ — только у отвеченной, решение по машинной — свойство находки.
func TestFindingsAdapter_List(t *testing.T) {
	t.Parallel()
	a, m := newFindingPorts(t)
	open := auditRecord
	open.State, open.Decided = finding.StateOpen, nil
	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{
		Findings: []finding.Finding{auditRecord, open, machineMark}, Runs: []finding.Run{{Audit: "xpm-audit", Lens: "point-cut", At: findingAt}},
	}, nil).Once()

	got, err := a.List(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	openView := auditView
	openView.State, openView.Decided = finding.StateOpen, nil
	require.Equal(t, &exchange.MapFindings{
		Findings: []exchange.MapFinding{auditView, openView, machineView},
		Runs:     []exchange.FindingRun{{Audit: "xpm-audit", Lens: "point-cut", At: findingAt}},
	}, got)

	failure := errors.New("db down")
	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
	_, err = a.List(context.Background(), "p1", "clinic")
	require.ErrorIs(t, err, failure)
}

// Прогон — полями finding: ключ, луч, тяжесть и тексты каждой находки, границы и время прогона.
func TestFindingsAdapter_RunFile(t *testing.T) {
	t.Parallel()
	a, m := newFindingPorts(t)
	in := exchange.SyncFindingsInput{
		ProjectID: "p1", Slug: "clinic", Audit: "xpm-audit", Lenses: []string{"point-cut"}, Refs: []string{"xpm:point:clinic/3"}, At: findingAt,
		Findings: []exchange.RunFinding{{
			FindingKey: exchange.FindingKey{Code: "XPM-A12", Ref: "xpm:point:clinic/3", Field: "name"}, Lens: "point-cut",
			Severity: finding.SeverityWarning, Title: "t", Risk: "r", Suggestion: "s", Evidence: "e",
		}},
	}
	m.codec.EXPECT().EncodeRun(finding.RunInput{
		Audit: "xpm-audit", Lenses: []string{"point-cut"}, Refs: []string{"xpm:point:clinic/3"}, At: findingAt,
		Findings: []finding.RunFinding{{
			Key: finding.Key{Code: "XPM-A12", Ref: "xpm:point:clinic/3", Field: "name"}, Lens: "point-cut",
			Severity: finding.SeverityWarning, Title: "t", Risk: "r", Suggestion: "s", Evidence: "e",
		}},
	}).Return([]byte("{}"), nil).Once()

	data, err := a.RunFile(in)

	require.NoError(t, err)
	require.Equal(t, []byte("{}"), data)

	in.Lenses = nil
	_, err = a.RunFile(in)
	require.ErrorIs(t, err, exchange.ErrFindingInvalid)
	require.ErrorContains(t, err, "lenses", "the reason goes to the log")
}

// Итог слияния ложится в базу в транзакции вызывающего: прогоны — полями finding, ответ — находки после прогона.
func TestFindingsAdapter_Sync(t *testing.T) {
	t.Parallel()
	a, m := newFindingPorts(t)
	ctx := pgkit.WithTestTx(context.Background())
	runs := []finding.Run{{Audit: "xpm-audit", Lens: "point-cut", At: findingAt}}
	m.repo.EXPECT().List(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{}}, nil).Once()
	m.repo.EXPECT().PutRuns(mock.MatchedBy(pgkit.InTx), "p1", "clinic", runs).Return(nil).Once()
	m.repo.EXPECT().List(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{}, Runs: runs}, nil).Once()

	got, changed, err := a.Sync(ctx, "p1", "clinic", nil, []exchange.FindingRun{{Audit: "xpm-audit", Lens: "point-cut", At: findingAt}})

	require.NoError(t, err)
	require.False(t, changed)
	require.Equal(t, &exchange.MapFindings{Findings: []exchange.MapFinding{}, Runs: []exchange.FindingRun{{Audit: "xpm-audit", Lens: "point-cut", At: findingAt}}}, got)

	m.codec.EXPECT().Parse([]byte("x")).Return(finding.Document{}, finding.ErrInvalidFile).Once()
	_, _, err = a.Sync(ctx, "p1", "clinic", []byte("x"), nil)
	require.ErrorIs(t, err, exchange.ErrLayerUtilityFailed, "the helper wrote the merged file: a file off the schema is its failure")
}

// Ответ — полями finding с подписью и временем вызывающего; находка после ответа — в типах exchange.
func TestFindingsAdapter_Answer(t *testing.T) {
	t.Parallel()
	a, m := newFindingPorts(t)
	open := auditRecord
	open.State, open.Decided = finding.StateOpen, nil
	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{open}}, nil).Once()
	m.repo.EXPECT().Update(mock.Anything, "p1", "clinic", auditRecord).Return(nil).Once()

	got, changed, err := a.Answer(context.Background(), exchange.AnswerFindingInput{
		ProjectID: "p1", Slug: "clinic", FindingKey: exchange.FindingKey{Code: "XPM-A12", Ref: "xpm:point:clinic/3", Field: "name"},
		Answer: finding.StateAccepted, Why: "так",
	}, "Аналитик", "2026-12-03T01:55:00Z", nil)

	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, auditView, *got)

	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{}}, nil).Once()
	m.repo.EXPECT().Check(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
	_, _, err = a.Answer(context.Background(), exchange.AnswerFindingInput{ProjectID: "p1", Slug: "clinic", Answer: finding.StateFix}, "Аналитик", findingAt, nil)
	require.ErrorIs(t, err, exchange.ErrFindingNotFound)

	acted := finding.CheckItem{Key: finding.Key{Code: "XPM-C06", Ref: "xpm:point:clinic/2"}, Severity: finding.SeverityWarning, Title: "метка"}
	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{}}, nil).Once()
	m.repo.EXPECT().Check(mock.Anything, "p1", "clinic").Return(&finding.Check{CheckedAt: checkTime, Items: []finding.CheckItem{acted}}, nil).Once()
	_, _, err = a.Answer(context.Background(), exchange.AnswerFindingInput{
		ProjectID: "p1", Slug: "clinic", FindingKey: exchange.FindingKey(acted.Key), Answer: finding.StateFix,
	}, "Аналитик", findingAt, []string{"XPM-C06"})
	require.ErrorIs(t, err, exchange.ErrFindingAnswerNotAllowed, "the rules with act reach finding")
}

// checkTime — время проверки карты утилитой слоя в тестах адаптера.
var checkTime = time.Date(2026, 12, 3, 1, 41, 7, 0, time.UTC)

// Итог проверки — полями finding в типах exchange и обратно; проверки не было — nil.
func TestFindingsAdapter_Check(t *testing.T) {
	t.Parallel()
	a, m := newFindingPorts(t)
	stored := &finding.Check{Revision: 3, CheckedAt: checkTime, Items: []finding.CheckItem{
		{Key: finding.Key{Code: "XPM-C02", Ref: "xpm:point:clinic/5", Field: "channel"}, Severity: finding.SeverityHint, Title: "нет канала"},
	}}
	view := exchange.MapCheck{Revision: 3, CheckedAt: checkTime, Items: []exchange.CheckItem{
		{FindingKey: exchange.FindingKey{Code: "XPM-C02", Ref: "xpm:point:clinic/5", Field: "channel"}, Severity: finding.SeverityHint, Title: "нет канала"},
	}}
	m.repo.EXPECT().Check(mock.Anything, "p1", "clinic").Return(stored, nil).Once()
	m.repo.EXPECT().Check(mock.Anything, "p1", "atlas").Return(nil, nil).Once()
	m.repo.EXPECT().PutCheck(mock.MatchedBy(pgkit.InTx), "p1", "clinic", *stored).Return(false, nil).Once()

	got, err := a.Check(context.Background(), "p1", "clinic")
	require.NoError(t, err)
	require.Equal(t, &view, got)
	none, err := a.Check(context.Background(), "p1", "atlas")
	require.NoError(t, err)
	require.Nil(t, none)
	require.NoError(t, a.RecordCheck(context.Background(), "p1", "clinic", view))
	require.ErrorIs(t, a.RecordCheck(context.Background(), "p1", "clinic", exchange.MapCheck{Revision: -1}), exchange.ErrLayerUtilityFailed)
}

// Файл находок из базы — как есть; ни находок, ни прогонов в базе — как есть.
func TestFindingsAdapter_ExportAndUntouched(t *testing.T) {
	t.Parallel()
	a, m := newFindingPorts(t)
	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{auditRecord}}, nil).Once()
	m.codec.EXPECT().Encode("xpm:map:clinic", []finding.Finding{auditRecord}).Return([]byte("context: 1\n"), nil).Once()
	m.repo.EXPECT().Untouched(mock.Anything, "p1", "clinic").Return(true, nil).Once()

	data, err := a.Export(context.Background(), "p1", "clinic")
	require.NoError(t, err)
	require.Equal(t, []byte("context: 1\n"), data)
	untouched, err := a.Untouched(context.Background(), "p1", "clinic")
	require.NoError(t, err)
	require.True(t, untouched)
}

// Загрузка: разбор файла находок — до записи, запись — шагом Save в транзакции вызывающего; файл не по схеме —
// ErrInvalidMapFiles.
func TestFindingsAdapter_PrepareFindings(t *testing.T) {
	t.Parallel()
	a, m := newFindingPorts(t)
	ctx := pgkit.WithTestTx(context.Background())
	m.codec.EXPECT().Parse([]byte("context: 1\n")).Return(finding.Document{MapRef: "xpm:map:clinic", Findings: []finding.Finding{auditRecord}}, nil).Once()

	save, err := a.PrepareFindings(ctx, "p1", "clinic", []byte("context: 1\n"))
	require.NoError(t, err)

	replace := m.repo.EXPECT().Replace(mock.MatchedBy(pgkit.InTx), "p1", "clinic", []finding.Finding{auditRecord}).Return(nil).Once()
	runs := m.repo.EXPECT().ReplaceRuns(mock.MatchedBy(pgkit.InTx), "p1", "clinic", []finding.Run{{Audit: "xpm-audit", Lens: "point-cut", At: findingAt}}).
		Return(nil).Once().NotBefore(replace)
	m.repo.EXPECT().DeleteCheck(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(nil).Once().NotBefore(runs)
	require.NoError(t, save(ctx))

	m.repo.EXPECT().Replace(mock.Anything, "p1", "clinic", []finding.Finding{auditRecord}).Return(finding.ErrNotFound).Once()
	require.ErrorIs(t, save(ctx), exchange.ErrNotFound)

	m.codec.EXPECT().Parse([]byte("x")).Return(finding.Document{}, finding.ErrInvalidFile).Once()
	_, err = a.PrepareFindings(ctx, "p1", "clinic", []byte("x"))
	require.ErrorIs(t, err, exchange.ErrInvalidMapFiles)
}

// Каждая ошибка метода finding.Trusted, который зовёт адаптер, — свой sentinel exchange; finding до exchange не
// доходит, сбой — как есть.
func TestFindingsAdapter_Errors(t *testing.T) {
	t.Parallel()
	translate := map[string]struct {
		fn   func(error) error
		want map[error]error
	}{
		"RunFile": {answerErr, map[error]error{finding.ErrInvalid: exchange.ErrFindingInvalid}},
		"AnswerFinding": {answerErr, map[error]error{
			finding.ErrNotFound: exchange.ErrFindingNotFound, finding.ErrInvalid: exchange.ErrFindingInvalid,
			finding.ErrWhyRequired: exchange.ErrFindingWhyRequired, finding.ErrAnswerNotAllowed: exchange.ErrFindingAnswerNotAllowed,
		}},
		"RecordCheck": {checkErr, map[error]error{finding.ErrNotFound: exchange.ErrNotFound, finding.ErrInvalid: exchange.ErrLayerUtilityFailed}},
		"SyncFindings": {syncErr, map[error]error{
			finding.ErrNotFound: exchange.ErrNotFound, finding.ErrInvalidFile: exchange.ErrLayerUtilityFailed,
			finding.ErrFormatVersionMismatch: exchange.ErrLayerUtilityFailed,
		}},
		"PrepareFindings": {prepareErr, map[error]error{
			finding.ErrInvalidFile: exchange.ErrInvalidMapFiles, finding.ErrFormatVersionMismatch: exchange.ErrFormatVersionMismatch,
		}},
		"SaveFindings": {storeErr, map[error]error{finding.ErrNotFound: exchange.ErrNotFound}},
	}
	for method, tr := range translate {
		for _, err := range finding.TrustedErrors[method] {
			want, ok := tr.want[err]
			require.True(t, ok, "%s: %v has no translation", method, err)
			got := tr.fn(err)
			require.ErrorIs(t, got, want, "%s: %v", method, err)
			require.NotErrorIs(t, got, err, "%s: %v reaches exchange", method, err)
		}
		failure := errors.New("db down")
		require.Equal(t, failure, tr.fn(failure), method)
		require.NoError(t, tr.fn(nil), method)
	}
	for _, method := range []string{"ListFindings", "ExportFindings", "UntouchedFindings", "LastCheck"} {
		require.Empty(t, finding.TrustedErrors[method], "%s returns only infrastructure failures, the adapter passes them as is", method)
	}
}

// Слияние прогона — на снимке форка проекта: ключи помощника по спискам в типах exchange; каждая ошибка
// MergeMapFindings — свой sentinel exchange.
func TestProjectAdapter_MergeFindings(t *testing.T) {
	t.Parallel()
	a, m := newProjectPorts(t)
	key := project.FindingKey{Code: "XPM-A12", Ref: "xpm:point:clinic/3", Field: "name"}
	m.projects.EXPECT().GetByID(mock.Anything, "p1").Return(acme, nil).Once()
	m.fork.EXPECT().MergeFindings(mock.Anything, "/projects/acme", "clinic", []byte("xpm: 4\n"), []byte("f"), []byte("{}")).Return(&project.MergedFindings{
		File: []byte("context: 1\n"), Added: []project.FindingKey{key}, Updated: []project.FindingKey{}, Removed: []project.FindingKey{key},
		Report: []project.FindingKey{key}, Taken: []project.FindingKey{}, Neighbor: []project.FindingKey{key}, Lost: []project.FindingKey{},
	}, nil).Once()

	got, err := a.MergeFindings(context.Background(), "p1", "clinic", []byte("xpm: 4\n"), []byte("f"), []byte("{}"))

	require.NoError(t, err)
	k := exchange.FindingKey{Code: "XPM-A12", Ref: "xpm:point:clinic/3", Field: "name"}
	require.Equal(t, &exchange.MergedFindings{
		File: []byte("context: 1\n"), Added: []exchange.FindingKey{k}, Updated: []exchange.FindingKey{}, Removed: []exchange.FindingKey{k},
		Report: []exchange.FindingKey{k}, Taken: []exchange.FindingKey{}, Neighbor: []exchange.FindingKey{k}, Lost: []exchange.FindingKey{},
	}, got)

	_, err = a.MergeFindings(context.Background(), "p1", "Clinic!", nil, nil, nil)
	require.ErrorIs(t, err, exchange.ErrMapNotFound)

	translated := map[error]error{
		project.ErrNotFound:              exchange.ErrNotFound,
		project.ErrInvalidMapFolder:      exchange.ErrMapNotFound,
		project.ErrStrategyUnavailable:   exchange.ErrStrategyUnavailable,
		project.ErrOutsideProjects:       exchange.ErrStrategyUnavailable,
		project.ErrStrategyNotFound:      exchange.ErrStrategyUnavailable,
		project.ErrUnreadableMapFile:     exchange.ErrInvalidMapFiles,
		project.ErrFormatVersionMismatch: exchange.ErrFormatVersionMismatch,
		project.ErrLayerUtilityFailed:    exchange.ErrLayerUtilityFailed,
		project.ErrMergeRefused:          exchange.ErrFindingInvalid,
	}
	for _, err := range project.TrustedErrors["MergeMapFindings"] {
		want, ok := translated[err]
		require.True(t, ok, "%v has no translation", err)
		got := mergeErr(err)
		require.ErrorIs(t, got, want, "%v", err)
		require.NotErrorIs(t, got, err, "%v reaches exchange", err)
	}
	failure := errors.New("db down")
	require.Equal(t, failure, mergeErr(failure))
}

// Папки карт с файлом находок при последней загрузке или записи — ключами проекта и карты.
func TestProjectAdapter_WithFindings(t *testing.T) {
	t.Parallel()
	a, m := newProjectPorts(t)
	held := project.Fingerprints([]project.MapFile{
		{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n")}, {Name: "docs/xpm/clinic/map.findings.yaml", Data: []byte("context: 1\n")},
	})
	none := project.Fingerprints([]project.MapFile{{Name: "docs/xpm/zeta/map.yaml", Data: []byte("xpm: 4\n")}})
	m.folders.EXPECT().ListAll(mock.Anything).Return([]*project.MapFolder{
		{ProjectID: "p1", Slug: "clinic", Files: held}, {ProjectID: "p2", Slug: "zeta", Files: none},
	}, nil).Once()

	keys, err := a.WithFindings(context.Background())

	require.NoError(t, err)
	require.Equal(t, []exchange.FolderKey{{ProjectID: "p1", Slug: "clinic"}}, keys)

	failure := errors.New("db down")
	m.folders.EXPECT().ListAll(mock.Anything).Return(nil, failure).Once()
	_, err = a.WithFindings(context.Background())
	require.ErrorIs(t, err, failure)
}
