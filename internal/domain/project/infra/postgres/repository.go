package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/project/infra/postgres/db"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

type Repository struct {
	q *db.Queries
}

func NewRepository(database *pgkit.DB) project.ProjectRepository {
	return &Repository{q: db.New(database)}
}

func (r *Repository) Insert(ctx context.Context, p *project.Project) error {
	row, err := r.q.InsertProject(ctx, db.InsertProjectParams{
		Org: p.Org, Name: p.Name, Strategy: p.Strategy, State: string(p.State), Origin: string(p.Origin),
		Description: description(p.Description),
	})
	if err != nil {
		return fmt.Errorf("project repo: insert: %w", uniqueErr(err))
	}
	p.ID = pgkit.UUIDString(row.ID)
	p.Version = int(row.Version)
	p.CreatedAt, p.UpdatedAt = row.CreatedAt.Time, row.UpdatedAt.Time
	return nil
}

func (r *Repository) GetByID(ctx context.Context, id string) (*project.Project, error) {
	uid, err := pgkit.ParseUUID(id)
	if err != nil {
		return nil, project.ErrNotFound
	}
	row, err := r.q.GetProjectByID(ctx, uid)
	if pgkit.IsNoRows(err) {
		return nil, project.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("project repo: get by id: %w", err)
	}
	return rowToProject(row), nil
}

func (r *Repository) GetByOrg(ctx context.Context, org string) (*project.Project, error) {
	row, err := r.q.GetProjectByOrg(ctx, org)
	if pgkit.IsNoRows(err) {
		return nil, project.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("project repo: get by org: %w", err)
	}
	return rowToProject(row), nil
}

func (r *Repository) Update(ctx context.Context, p *project.Project) error {
	id, err := pgkit.ParseUUID(p.ID)
	if err != nil {
		return fmt.Errorf("project repo: update: %w", err)
	}
	row, err := r.q.UpdateProject(ctx, db.UpdateProjectParams{
		ID: id, Version: int32(p.Version), Strategy: p.Strategy, Description: description(p.Description), State: string(p.State),
	})
	if pgkit.IsNoRows(err) {
		return project.ErrConcurrentUpdate
	}
	if err != nil {
		return fmt.Errorf("project repo: update: %w", uniqueErr(err))
	}
	p.Version, p.UpdatedAt = int(row.Version), row.UpdatedAt.Time
	return nil
}

func (r *Repository) List(ctx context.Context, page paging.Page, builtin []string, state project.State) ([]*project.Project, error) {
	rows, err := r.q.ListProjects(ctx, db.ListProjectsParams{
		Builtin: builtin, PageSize: int32(page.Size), PageOffset: int32(page.Offset()), State: stateFilter(state),
	})
	if err != nil {
		return nil, fmt.Errorf("project repo: list: %w", err)
	}
	out := make([]*project.Project, 0, len(rows))
	for _, row := range rows {
		out = append(out, rowToProject(row))
	}
	return out, nil
}

func (r *Repository) Counts(ctx context.Context) (project.StateCounts, error) {
	row, err := r.q.CountProjectStates(ctx)
	if err != nil {
		return project.StateCounts{}, fmt.Errorf("project repo: count: %w", err)
	}
	return project.StateCounts{Active: int(row.Active), Archived: int(row.Archived)}, nil
}

// stateFilter — отбор перечня по состоянию: пусто — без отбора.
func stateFilter(state project.State) *string {
	if state == "" {
		return nil
	}
	s := string(state)
	return &s
}

// uniqueErr — нарушение уникальности пути — форк держит другой проект; организации — её проект подключили
// параллельно.
func uniqueErr(err error) error {
	var pgErr *pgconn.PgError
	switch {
	case !pgkit.IsUniqueViolation(err) || !errors.As(err, &pgErr):
		return err
	case pgErr.ConstraintName == "projects_strategy_key":
		return project.ErrStrategyTaken
	}
	return project.ErrConcurrentUpdate
}

// description — описание проекта для колонки: пусто — NULL, описания нет.
func description(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func rowToProject(row db.Project) *project.Project {
	p := &project.Project{
		ID: pgkit.UUIDString(row.ID), Org: row.Org, Name: row.Name, Strategy: row.Strategy,
		State: project.State(row.State), Origin: project.Origin(row.Origin), Version: int(row.Version),
		CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time,
	}
	if row.Description != nil {
		p.Description = *row.Description
	}
	return p
}
