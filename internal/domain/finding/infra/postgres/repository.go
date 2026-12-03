package postgres

import (
	"context"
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
		why, by, at := decision(f)
		err = r.q.InsertFinding(ctx, db.InsertFindingParams{
			ProjectID: id, MapRef: mapRefPrefix + slug, Seq: int32(i + 1), Code: f.Code, Ref: f.Ref, Field: f.Field,
			Audit: f.Audit, Lens: f.Lens, Severity: f.Severity, Title: f.Title, Risk: f.Risk, Suggestion: f.Suggestion,
			Evidence: f.Evidence, FoundAt: f.At, State: f.State, DecidedBy: by, DecidedAt: at, DecidedWhy: why,
			InFile: f.InFile,
		})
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
