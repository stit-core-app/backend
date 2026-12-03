package module

import (
	"context"
	"errors"
	"fmt"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/finding"
)

// findingsAdapter — порт exchange.Findings к домену finding.
type findingsAdapter struct {
	findings *finding.Trusted
}

func newFindingsAdapter(f *finding.Trusted) *findingsAdapter { return &findingsAdapter{findings: f} }

func (a *findingsAdapter) List(ctx context.Context, projectID, slug string) (*exchange.MapFindings, error) {
	found, err := a.findings.ListFindings(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	return mapFindings(found), nil
}

func (a *findingsAdapter) RunFile(in exchange.SyncFindingsInput) ([]byte, error) {
	run := finding.RunInput{
		Audit: in.Audit, Lenses: in.Lenses, Refs: in.Refs, At: in.At, Findings: make([]finding.RunFinding, len(in.Findings)),
	}
	for i, f := range in.Findings {
		run.Findings[i] = finding.RunFinding{
			Key: finding.Key(f.FindingKey), Lens: f.Lens, Severity: f.Severity, Title: f.Title, Risk: f.Risk,
			Suggestion: f.Suggestion, Evidence: f.Evidence,
		}
	}
	data, err := a.findings.RunFile(run)
	return data, answerErr(err)
}

func (a *findingsAdapter) Sync(ctx context.Context, projectID, slug string, file []byte, runs []exchange.FindingRun) (*exchange.MapFindings, bool, error) {
	in := make([]finding.Run, len(runs))
	for i, r := range runs {
		in[i] = finding.Run(r)
	}
	after, changed, err := a.findings.SyncFindings(ctx, projectID, slug, file, in)
	if err != nil {
		return nil, false, syncErr(err)
	}
	return mapFindings(after), changed, nil
}

func (a *findingsAdapter) Answer(ctx context.Context, in exchange.AnswerFindingInput, by, at string, acts []string) (*exchange.MapFinding, bool, error) {
	f, changed, err := a.findings.AnswerFinding(ctx, finding.AnswerInput{
		ProjectID: in.ProjectID, Slug: in.Slug, Key: finding.Key(in.FindingKey), State: in.Answer, Why: in.Why, By: by, At: at,
		Acts: acts,
	})
	if err != nil {
		return nil, false, answerErr(err)
	}
	out := mapFinding(*f)
	return &out, changed, nil
}

func (a *findingsAdapter) Check(ctx context.Context, projectID, slug string) (*exchange.MapCheck, error) {
	c, err := a.findings.LastCheck(ctx, projectID, slug)
	if err != nil || c == nil {
		return nil, err
	}
	out := &exchange.MapCheck{Revision: c.Revision, CheckedAt: c.CheckedAt, Items: make([]exchange.CheckItem, len(c.Items))}
	for i, it := range c.Items {
		out.Items[i] = exchange.CheckItem{FindingKey: exchange.FindingKey(it.Key), Severity: it.Severity, Title: it.Title}
	}
	return out, nil
}

func (a *findingsAdapter) RecordCheck(ctx context.Context, projectID, slug string, c exchange.MapCheck) error {
	in := finding.Check{Revision: c.Revision, CheckedAt: c.CheckedAt, Items: make([]finding.CheckItem, len(c.Items))}
	for i, it := range c.Items {
		in.Items[i] = finding.CheckItem{Key: finding.Key(it.FindingKey), Severity: it.Severity, Title: it.Title}
	}
	return checkErr(a.findings.RecordCheck(ctx, projectID, slug, in))
}

func (a *findingsAdapter) Export(ctx context.Context, projectID, slug string) ([]byte, error) {
	return a.findings.ExportFindings(ctx, projectID, slug)
}

func (a *findingsAdapter) PrepareFindings(ctx context.Context, projectID, slug string, source []byte) (exchange.Save, error) {
	found, err := a.findings.PrepareFindings(ctx, slug, source)
	if err != nil {
		return nil, prepareErr(err)
	}
	return func(ctx context.Context) error {
		return storeErr(a.findings.SaveFindings(ctx, projectID, slug, found))
	}, nil
}

func (a *findingsAdapter) Untouched(ctx context.Context, projectID, slug string) (bool, error) {
	return a.findings.UntouchedFindings(ctx, projectID, slug)
}

// mapFindings — находки карты в типах exchange.
func mapFindings(m *finding.MapFindings) *exchange.MapFindings {
	out := &exchange.MapFindings{Findings: make([]exchange.MapFinding, len(m.Findings)), Runs: make([]exchange.FindingRun, len(m.Runs))}
	for i, f := range m.Findings {
		out.Findings[i] = mapFinding(f)
	}
	for i, r := range m.Runs {
		out.Runs[i] = exchange.FindingRun(r)
	}
	return out
}

// mapFinding — находка в типах exchange: решение ли это по машинной находке — свойство находки.
func mapFinding(f finding.Finding) exchange.MapFinding {
	out := exchange.MapFinding{
		FindingKey: exchange.FindingKey(f.Key), Audit: f.Audit, Lens: f.Lens, Severity: f.Severity, Title: f.Title, Risk: f.Risk,
		Suggestion: f.Suggestion, Evidence: f.Evidence, At: f.At, State: f.State, Machine: f.Machine(), InFile: f.InFile,
	}
	if f.Decided != nil {
		d := exchange.FindingDecision(*f.Decided)
		out.Decided = &d
	}
	return out
}

// answerErr переводит ошибки прогона и ответа finding.Trusted в ошибки exchange: не по форме — с причиной, нет причины
// ответа, нет находки; nil и сбой инфраструктуры — как есть.
func answerErr(err error) error {
	switch {
	case errors.Is(err, finding.ErrInvalid):
		return fmt.Errorf("%w: %s", exchange.ErrFindingInvalid, err.Error())
	case errors.Is(err, finding.ErrWhyRequired):
		return exchange.ErrFindingWhyRequired
	case errors.Is(err, finding.ErrAnswerNotAllowed):
		return fmt.Errorf("%w: %s", exchange.ErrFindingAnswerNotAllowed, err.Error())
	case errors.Is(err, finding.ErrNotFound):
		return exchange.ErrFindingNotFound
	}
	return err
}

// checkErr — отказ записи итога проверки: итог собран из вывода утилиты, не по форме — сбой утилиты; проекта нет — как
// у записи находок.
func checkErr(err error) error {
	if errors.Is(err, finding.ErrInvalid) {
		return fmt.Errorf("%w: map check: %s", exchange.ErrLayerUtilityFailed, err.Error())
	}
	return storeErr(err)
}

// syncErr — отказ записи итога слияния: итог пишет помощник общей проверки, файл не по схеме — сбой утилиты, а не
// ошибка прогона; остальное — как у записи находок.
func syncErr(err error) error {
	if errors.Is(err, finding.ErrInvalidFile) || errors.Is(err, finding.ErrFormatVersionMismatch) {
		return fmt.Errorf("%w: merged findings: %s", exchange.ErrLayerUtilityFailed, err.Error())
	}
	return storeErr(err)
}

// prepareErr — файл находок загрузки не по схеме — файлы карты не по схемам слоя, с причиной; другой номер формата — как
// у карты; сбой инфраструктуры — как есть.
func prepareErr(err error) error {
	switch {
	case errors.Is(err, finding.ErrInvalidFile):
		return fmt.Errorf("%w: %s", exchange.ErrInvalidMapFiles, err.Error())
	case errors.Is(err, finding.ErrFormatVersionMismatch):
		return exchange.ErrFormatVersionMismatch
	}
	return err
}

// storeErr — запись находок карты: нет проекта — ErrNotFound; nil и сбой инфраструктуры — как есть.
func storeErr(err error) error {
	if errors.Is(err, finding.ErrNotFound) {
		return exchange.ErrNotFound
	}
	return err
}
