package finding

import (
	"context"
	"fmt"
	"slices"

	"go.uber.org/fx"

	"git.stit.tech/stit-core/golibinfra/pgkit"
)

type TrustedDeps struct {
	fx.In

	Findings FindingRepository
	Codec    FindingsCodec
	Tx       pgkit.Transactor
}

// Trusted — операции finding для обмена с файлами и ворот записи карт, без policy: решение принял вызывающий, и берут
// их только адаптеры module/ потребителей (archtest).
type Trusted struct {
	d TrustedDeps
}

// TrustedErrors — ошибки каждого метода Trusted, кроме сбоев инфраструктуры: адаптер потребителя переводит ошибки
// методов, которые зовёт; перечень держат тест Trusted и archtest.
var TrustedErrors = map[string][]error{
	"ListFindings":      {},
	"RunFile":           {ErrInvalid},
	"SyncFindings":      {ErrNotFound, ErrInvalidFile, ErrFormatVersionMismatch},
	"AnswerFinding":     {ErrNotFound, ErrInvalid, ErrWhyRequired, ErrAnswerNotAllowed},
	"LastCheck":         {},
	"RecordCheck":       {ErrNotFound, ErrInvalid},
	"ExportFindings":    {},
	"PrepareFindings":   {ErrInvalidFile, ErrFormatVersionMismatch},
	"SaveFindings":      {ErrNotFound},
	"UntouchedFindings": {},
}

func NewTrusted(d TrustedDeps) *Trusted { return &Trusted{d: d} }

// ListFindings — находки карты slug проекта: записи файла по его порядку, метки — за ними; прогоны аудита.
func (t *Trusted) ListFindings(ctx context.Context, projectID, slug string) (*MapFindings, error) {
	return t.d.Findings.List(ctx, projectID, slug)
}

// RunFile — прогон аудита in в форме run.json помощника слияния: у каждой находки — аудит и время прогона. Прогон не
// по форме — ErrInvalid.
func (t *Trusted) RunFile(in RunInput) ([]byte, error) {
	if bad := invalidRun(in); bad != "" {
		return nil, fmt.Errorf("%w: %s", ErrInvalid, bad)
	}
	return t.d.Codec.EncodeRun(in)
}

// SyncFindings — находки карты slug проекта после прогона аудита, в транзакции вызывающего: записи файла находок file,
// слитого с прогоном помощником (nil — записей нет), заменяют записи файла в базе, метки остаются за ними; прогоны
// runs — с новым временем. Ответ — находки после прогона и true, если записи файла изменились. Нет проекта —
// ErrNotFound.
func (t *Trusted) SyncFindings(ctx context.Context, projectID, slug string, file []byte, runs []Run) (*MapFindings, bool, error) {
	records := []Finding{}
	if file != nil {
		doc, err := parse(t.d.Codec, slug, file)
		if err != nil {
			return nil, false, err
		}
		records = doc.Findings
	}
	var out *MapFindings
	var changed bool
	err := t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		cur, err := t.d.Findings.List(txCtx, projectID, slug)
		if err != nil {
			return err
		}
		marks := slices.DeleteFunc(slices.Clone(cur.Findings), func(f Finding) bool { return f.InFile })
		changed = !slices.EqualFunc(inFile(cur.Findings), records, same)
		if changed {
			err = t.d.Findings.Replace(txCtx, projectID, slug, append(records, marks...))
		}
		if err == nil {
			err = t.d.Findings.PutRuns(txCtx, projectID, slug, runs)
		}
		if err == nil {
			out, err = t.d.Findings.List(txCtx, projectID, slug)
		}
		return err
	})
	if err != nil {
		return nil, false, err
	}
	return out, changed, nil
}

// AnswerFinding — ответ на находку карты по ключу в транзакции вызывающего: находка после ответа и true, если она
// изменилась. Находка последней проверки, которой в базе нет, ответом становится решением по машинной находке; у него
// «Отменить» убирает запись, «Нужна правка» — метка только в базе. Ошибку проверки и правило с признаком act ответом не
// закрывают — ErrAnswerNotAllowed; находки нет — ErrNotFound.
func (t *Trusted) AnswerFinding(ctx context.Context, in AnswerInput) (*Finding, bool, error) {
	var out Finding
	var changed bool
	err := t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		cur, fresh, err := answering(txCtx, t.d.Findings, in)
		if err == nil {
			err = closedByAnswer(cur, in)
		}
		if err != nil {
			return err
		}
		out, changed, err = answered(cur, in)
		switch {
		case err != nil || !changed:
			return err
		case out.Machine() && out.State == StateOpen:
			return t.d.Findings.Delete(txCtx, in.ProjectID, in.Slug, in.Key)
		}
		out.InFile = !out.Machine() || out.State != StateFix
		if fresh {
			return t.d.Findings.Append(txCtx, in.ProjectID, in.Slug, out)
		}
		return t.d.Findings.Update(txCtx, in.ProjectID, in.Slug, out)
	})
	if err != nil {
		return nil, false, err
	}
	return &out, changed, nil
}

// LastCheck — итог последней проверки карты slug проекта утилитой слоя; проверки не было — nil.
func (t *Trusted) LastCheck(ctx context.Context, projectID, slug string) (*Check, error) {
	return t.d.Findings.Check(ctx, projectID, slug)
}

// RecordCheck запоминает итог проверки c карты slug проекта, если файлы проверены на большем счётчике записей, чем
// запомненный итог; тогда метки «Нужна правка» у машинных находок, которых проверка больше не даёт, уходят. Итог не по
// форме — ErrInvalid, нет проекта — ErrNotFound.
func (t *Trusted) RecordCheck(ctx context.Context, projectID, slug string, c Check) error {
	if bad := invalidCheck(c); bad != "" {
		return fmt.Errorf("%w: map check: %s", ErrInvalid, bad)
	}
	return t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		newer, err := t.d.Findings.PutCheck(txCtx, projectID, slug, c)
		var cur *MapFindings
		if err == nil && newer {
			cur, err = t.d.Findings.List(txCtx, projectID, slug)
		}
		if err != nil || !newer {
			return err
		}
		for _, f := range cur.Findings {
			if f.Machine() && !f.InFile && !slices.ContainsFunc(c.Items, func(it CheckItem) bool { return it.Key == f.Key }) {
				if err := t.d.Findings.Delete(txCtx, projectID, slug, f.Key); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// ExportFindings — файл находок карты slug проекта из базы: записи файла по порядку; записей нет — nil, файла быть не
// должно.
func (t *Trusted) ExportFindings(ctx context.Context, projectID, slug string) ([]byte, error) {
	cur, err := t.d.Findings.List(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	records := inFile(cur.Findings)
	if len(records) == 0 {
		return nil, nil
	}
	return t.d.Codec.Encode(mapRef(slug), records)
}

// PrepareFindings — находки карты slug из файла находок source как есть, с ответами; nil — файла нет, находок нет.
// Только разбор и проверки, без базы: в базу их кладёт SaveFindings.
func (t *Trusted) PrepareFindings(_ context.Context, slug string, source []byte) ([]Finding, error) {
	if source == nil {
		return []Finding{}, nil
	}
	doc, err := parse(t.d.Codec, slug, source)
	if err != nil {
		return nil, err
	}
	return doc.Findings, nil
}

// SaveFindings — находки findings заменяют находки карты slug проекта в транзакции вызывающего, метки уходят; прогоны
// аудита — по записям смыслового аудита: аудит, луч и последнее время. Итог проверки карты забывается: файлы карты
// взяты заново, список проверит их снова. Нет проекта — ErrNotFound.
func (t *Trusted) SaveFindings(ctx context.Context, projectID, slug string, findings []Finding) error {
	return t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		err := t.d.Findings.Replace(txCtx, projectID, slug, findings)
		if err == nil {
			err = t.d.Findings.ReplaceRuns(txCtx, projectID, slug, runsOf(findings))
		}
		if err == nil {
			err = t.d.Findings.DeleteCheck(txCtx, projectID, slug)
		}
		return err
	})
}

// UntouchedFindings — у карты slug проекта в базе нет ни находок, ни прогонов аудита: файл находок в базу не брали.
func (t *Trusted) UntouchedFindings(ctx context.Context, projectID, slug string) (bool, error) {
	return t.d.Findings.Untouched(ctx, projectID, slug)
}

// parse — файл находок карты slug: строгий разбор, записи по схеме, ключи не повторяются, адрес — этой карты.
func parse(codec FindingsCodec, slug string, data []byte) (Document, error) {
	doc, err := codec.Parse(data)
	if err != nil {
		return Document{}, err
	}
	if doc.MapRef != mapRef(slug) {
		return Document{}, fmt.Errorf("%w: map %q, not %s", ErrInvalidFile, doc.MapRef, mapRef(slug))
	}
	seen := map[Key]bool{}
	for i, f := range doc.Findings {
		bad := invalidRecord(f)
		if bad == "" && seen[f.Key] {
			bad = "the key code, ref, field repeats"
		}
		if bad != "" {
			return Document{}, fmt.Errorf("%w: finding %d: %s", ErrInvalidFile, i+1, bad)
		}
		seen[f.Key], doc.Findings[i].InFile = true, true
	}
	return doc, nil
}

// answering — находка ключа ответа in: из базы, а нет её там — находка последней проверки карты решением по машинной
// находке, которого в базе ещё нет (true). Нет ни той, ни другой — ErrNotFound.
func answering(ctx context.Context, repo FindingRepository, in AnswerInput) (Finding, bool, error) {
	cur, err := repo.List(ctx, in.ProjectID, in.Slug)
	if err != nil {
		return Finding{}, false, err
	}
	if i := slices.IndexFunc(cur.Findings, func(f Finding) bool { return f.Key == in.Key }); i >= 0 {
		return cur.Findings[i], false, nil
	}
	c, err := repo.Check(ctx, in.ProjectID, in.Slug)
	if err != nil {
		return Finding{}, false, err
	}
	if c != nil {
		if i := slices.IndexFunc(c.Items, func(it CheckItem) bool { return it.Key == in.Key }); i >= 0 {
			return machine(c.Items[i], c.CheckedAt), true, nil
		}
	}
	return Finding{}, false, ErrNotFound
}

// mapRef — адрес карты slug по канону слоёв методов.
func mapRef(slug string) string { return "xpm:map:" + slug }

// inFile — записи файла находок по порядку, без меток.
func inFile(findings []Finding) []Finding {
	return slices.DeleteFunc(slices.Clone(findings), func(f Finding) bool { return !f.InFile })
}

// same — одна и та же находка: все поля и ответ.
func same(a, b Finding) bool {
	da, db := a.Decided, b.Decided
	a.Decided, b.Decided = nil, nil
	return a == b && (da == nil) == (db == nil) && (da == nil || *da == *db)
}

// runsOf — прогоны аудита по записям файла: аудит и луч записи смыслового аудита, время — последнее из записей.
func runsOf(findings []Finding) []Run {
	out := []Run{}
	for _, f := range findings {
		if f.Machine() {
			continue
		}
		i := slices.IndexFunc(out, func(r Run) bool { return r.Audit == f.Audit && r.Lens == f.Lens })
		switch {
		case i < 0:
			out = append(out, Run{Audit: f.Audit, Lens: f.Lens, At: f.At})
		case moment(f.At).After(moment(out[i].At)):
			out[i].At = f.At
		}
	}
	return out
}
