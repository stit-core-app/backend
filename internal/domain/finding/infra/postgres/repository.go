package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"git.stit.tech/stit-core-app/backend/internal/domain/finding"
	"git.stit.tech/stit-core-app/backend/internal/domain/finding/infra/postgres/db"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

// mapRefPrefix — адрес карты целиком без slug: колонка map_ref хранит адрес по канону слоёв методов.
const mapRefPrefix = "xpm:map:"

type Repository struct {
	q *db.Queries
}

func NewRepository(database *pgkit.DB) finding.FindingRepository {
	return &Repository{q: db.New(database)}
}

// List — находки и прогоны карты; битый ID проекта — как проекта нет: ничего.
func (r *Repository) List(ctx context.Context, projectID, slug string) (*finding.MapFindings, error) {
	id, err := pgkit.ParseUUID(projectID)
	if err == nil {
		return r.list(ctx, id, slug)
	}
	return &finding.MapFindings{Findings: []finding.Finding{}, Runs: []finding.Run{}}, nil
}

func (r *Repository) list(ctx context.Context, id pgtype.UUID, slug string) (*finding.MapFindings, error) {
	out := &finding.MapFindings{Findings: []finding.Finding{}, Runs: []finding.Run{}}
	rows, err := r.q.ListFindings(ctx, db.ListFindingsParams{ProjectID: id, MapRef: mapRefPrefix + slug})
	var runs []db.ListFindingRunsRow
	if err == nil {
		runs, err = r.q.ListFindingRuns(ctx, db.ListFindingRunsParams{ProjectID: id, MapRef: mapRefPrefix + slug})
	}
	if err != nil {
		return nil, fmt.Errorf("finding repo: list: %w", err)
	}
	for _, row := range rows {
		f := finding.Finding{
			Key: finding.Key{Code: row.Code, Ref: row.Ref, Field: row.Field}, Audit: row.Audit, Lens: row.Lens,
			Severity: row.Severity, Title: row.Title, Risk: row.Risk, Suggestion: row.Suggestion, Evidence: row.Evidence,
			At: row.FoundAt, State: row.State, InFile: row.InFile,
		}
		if row.DecidedBy != nil && row.DecidedAt != nil {
			f.Decided = &finding.Decision{By: *row.DecidedBy, At: *row.DecidedAt}
			if row.DecidedWhy != nil {
				f.Decided.Why = *row.DecidedWhy
			}
		}
		out.Findings = append(out.Findings, f)
	}
	for _, row := range runs {
		out.Runs = append(out.Runs, finding.Run{Audit: row.Audit, Lens: row.Lens, At: row.RunAt})
	}
	return out, nil
}

func (r *Repository) Replace(ctx context.Context, projectID, slug string, findings []finding.Finding) error {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return finding.ErrNotFound
	}
	err = r.q.DeleteFindings(ctx, db.DeleteFindingsParams{ProjectID: id, MapRef: mapRefPrefix + slug})
	for i, f := range findings {
		if err != nil {
			break
		}
		err = r.q.InsertFinding(ctx, insertParams(id, slug, int32(i+1), f))
	}
	switch {
	case pgkit.IsForeignKeyViolation(err):
		return finding.ErrNotFound
	case err != nil:
		return fmt.Errorf("finding repo: replace: %w", err)
	}
	return nil
}

func (r *Repository) Update(ctx context.Context, projectID, slug string, f finding.Finding) error {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return finding.ErrNotFound
	}
	why, by, at := decision(f)
	n, err := r.q.UpdateFinding(ctx, db.UpdateFindingParams{
		ProjectID: id, MapRef: mapRefPrefix + slug, Code: f.Code, Ref: f.Ref, Field: f.Field, State: f.State,
		DecidedBy: by, DecidedAt: at, DecidedWhy: why, InFile: f.InFile,
	})
	switch {
	case err != nil:
		return fmt.Errorf("finding repo: update: %w", err)
	case n == 0:
		return finding.ErrNotFound
	}
	return nil
}

func (r *Repository) Delete(ctx context.Context, projectID, slug string, key finding.Key) error {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return finding.ErrNotFound
	}
	err = r.q.DeleteFinding(ctx, db.DeleteFindingParams{
		ProjectID: id, MapRef: mapRefPrefix + slug, Code: key.Code, Ref: key.Ref, Field: key.Field,
	})
	if err != nil {
		return fmt.Errorf("finding repo: delete: %w", err)
	}
	return nil
}

func (r *Repository) Append(ctx context.Context, projectID, slug string, f finding.Finding) error {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return finding.ErrNotFound
	}
	seq, err := r.q.NextFindingSeq(ctx, db.NextFindingSeqParams{ProjectID: id, MapRef: mapRefPrefix + slug})
	if err == nil {
		err = r.q.InsertFinding(ctx, insertParams(id, slug, seq, f))
	}
	switch {
	case pgkit.IsForeignKeyViolation(err):
		return finding.ErrNotFound
	case err != nil:
		return fmt.Errorf("finding repo: append: %w", err)
	}
	return nil
}

// checkItem — находка проверки в колонке items итога проверки.
type checkItem struct {
	Code     string `json:"code"`
	Ref      string `json:"ref"`
	Field    string `json:"field,omitempty"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
}

// Check — итог проверки карты; битый ID проекта — как проверки не было.
func (r *Repository) Check(ctx context.Context, projectID, slug string) (*finding.Check, error) {
	id, err := pgkit.ParseUUID(projectID)
	if err == nil {
		return r.check(ctx, id, slug)
	}
	return nil, nil
}

func (r *Repository) check(ctx context.Context, id pgtype.UUID, slug string) (*finding.Check, error) {
	row, err := r.q.GetMapCheck(ctx, db.GetMapCheckParams{ProjectID: id, MapRef: mapRefPrefix + slug})
	if pgkit.IsNoRows(err) {
		return nil, nil
	}
	var items []checkItem
	if err == nil {
		err = json.Unmarshal(row.Items, &items)
	}
	if err != nil {
		return nil, fmt.Errorf("finding repo: check: %w", err)
	}
	out := &finding.Check{Revision: int(row.Revision), CheckedAt: row.CheckedAt.Time.UTC(), Items: make([]finding.CheckItem, 0, len(items))}
	for _, it := range items {
		out.Items = append(out.Items, finding.CheckItem{
			Key: finding.Key{Code: it.Code, Ref: it.Ref, Field: it.Field}, Severity: it.Severity, Title: it.Title,
		})
	}
	return out, nil
}

func (r *Repository) PutCheck(ctx context.Context, projectID, slug string, c finding.Check) (bool, error) {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return false, finding.ErrNotFound
	}
	items := make([]checkItem, 0, len(c.Items))
	for _, it := range c.Items {
		items = append(items, checkItem{Code: it.Code, Ref: it.Ref, Field: it.Field, Severity: it.Severity, Title: it.Title})
	}
	data, err := json.Marshal(items)
	var n int64
	if err == nil {
		n, err = r.q.PutMapCheck(ctx, db.PutMapCheckParams{
			ProjectID: id, MapRef: mapRefPrefix + slug, Revision: int32(c.Revision), Items: data,
			CheckedAt: pgtype.Timestamptz{Time: c.CheckedAt, Valid: true},
		})
	}
	switch {
	case pgkit.IsForeignKeyViolation(err):
		return false, finding.ErrNotFound
	case err != nil:
		return false, fmt.Errorf("finding repo: put check: %w", err)
	}
	return n > 0, nil
}

// DeleteCheck — битый ID проекта — как проверки не было: забывать нечего.
func (r *Repository) DeleteCheck(ctx context.Context, projectID, slug string) error {
	id, err := pgkit.ParseUUID(projectID)
	if err == nil {
		err = r.q.DeleteMapCheck(ctx, db.DeleteMapCheckParams{ProjectID: id, MapRef: mapRefPrefix + slug})
		if err != nil {
			return fmt.Errorf("finding repo: delete check: %w", err)
		}
	}
	return nil
}

func (r *Repository) PutRuns(ctx context.Context, projectID, slug string, runs []finding.Run) error {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return finding.ErrNotFound
	}
	return putRuns(ctx, r.q, db.DeleteFindingRunsParams{ProjectID: id, MapRef: mapRefPrefix + slug}, runs)
}

func (r *Repository) ReplaceRuns(ctx context.Context, projectID, slug string, runs []finding.Run) error {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return finding.ErrNotFound
	}
	key := db.DeleteFindingRunsParams{ProjectID: id, MapRef: mapRefPrefix + slug}
	if err := r.q.DeleteFindingRuns(ctx, key); err != nil {
		return fmt.Errorf("finding repo: replace runs: %w", err)
	}
	return putRuns(ctx, r.q, key, runs)
}

// Untouched — у карты нет ни находок, ни прогонов; битый ID проекта — как проекта нет: не тронута.
func (r *Repository) Untouched(ctx context.Context, projectID, slug string) (bool, error) {
	id, err := pgkit.ParseUUID(projectID)
	if err == nil {
		return r.untouched(ctx, id, slug)
	}
	return true, nil
}

func (r *Repository) untouched(ctx context.Context, id pgtype.UUID, slug string) (bool, error) {
	touched, err := r.q.FindingsTouched(ctx, db.FindingsTouchedParams{ProjectID: id, MapRef: mapRefPrefix + slug})
	if err != nil {
		return false, fmt.Errorf("finding repo: untouched: %w", err)
	}
	return touched == nil || !*touched, nil
}

// insertParams — находка f карты slug проекта id на месте seq.
func insertParams(id pgtype.UUID, slug string, seq int32, f finding.Finding) db.InsertFindingParams {
	why, by, at := decision(f)
	return db.InsertFindingParams{
		ProjectID: id, MapRef: mapRefPrefix + slug, Seq: seq, Code: f.Code, Ref: f.Ref, Field: f.Field, Audit: f.Audit,
		Lens: f.Lens, Severity: f.Severity, Title: f.Title, Risk: f.Risk, Suggestion: f.Suggestion, Evidence: f.Evidence,
		FoundAt: f.At, State: f.State, DecidedBy: by, DecidedAt: at, DecidedWhy: why, InFile: f.InFile,
	}
}

// putRuns — прогоны runs карты key: того же аудита и луча — с новым временем; нет проекта — ErrNotFound.
func putRuns(ctx context.Context, q *db.Queries, key db.DeleteFindingRunsParams, runs []finding.Run) error {
	for _, run := range runs {
		err := q.PutFindingRun(ctx, db.PutFindingRunParams{
			ProjectID: key.ProjectID, MapRef: key.MapRef, Audit: run.Audit, Lens: run.Lens, RunAt: run.At,
		})
		switch {
		case pgkit.IsForeignKeyViolation(err):
			return finding.ErrNotFound
		case err != nil:
			return fmt.Errorf("finding repo: put runs: %w", err)
		}
	}
	return nil
}

// decision — колонки ответа находки f: причина, подпись и время; ответа нет — NULL, причины нет — NULL.
func decision(f finding.Finding) (*string, *string, *string) {
	if f.Decided == nil {
		return nil, nil, nil
	}
	var why *string
	if f.Decided.Why != "" {
		why = &f.Decided.Why
	}
	return why, &f.Decided.By, &f.Decided.At
}
