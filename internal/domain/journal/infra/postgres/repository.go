package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal/infra/postgres/db"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

// mapRefPrefix — адрес карты целиком без slug: колонка map_ref хранит адрес по канону слоёв методов.
const mapRefPrefix = "xpm:map:"

type Repository struct {
	q *db.Queries
}

func NewRepository(database *pgkit.DB) journal.JournalRepository {
	return &Repository{q: db.New(database)}
}

func (r *Repository) Save(ctx context.Context, j *journal.Journal) error {
	projectID, err := pgkit.ParseUUID(j.ProjectID)
	if err != nil {
		return journal.ErrNotFound
	}
	row, err := r.q.SaveJournal(ctx, db.SaveJournalParams{ProjectID: projectID, MapRef: j.Ref(), Source: j.Source})
	if pgkit.IsForeignKeyViolation(err) {
		return journal.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("journal repo: save: %w", err)
	}
	err = r.q.DeleteJournalChanges(ctx, row.ID)
	for i := 0; err == nil && i < len(j.Changes); i++ {
		err = r.q.InsertJournalChange(ctx, changeParams(row.ID, j.Changes[i]))
	}
	if err != nil {
		return fmt.Errorf("journal repo: save changes: %w", err)
	}
	j.ID = pgkit.UUIDString(row.ID)
	j.CreatedAt, j.UpdatedAt = row.CreatedAt.Time, row.UpdatedAt.Time
	return nil
}

func changeParams(journalID pgtype.UUID, c journal.Change) db.InsertJournalChangeParams {
	p := db.InsertJournalChangeParams{
		JournalID: journalID, N: int32(c.N), ChangedAt: c.At, Author: c.By, Action: c.Action, Refs: c.Refs,
	}
	if c.State != "" {
		p.State = &c.State
	}
	if c.Decided != nil {
		n := int32(c.Decided.N)
		p.DecidedN, p.DecidedBy, p.DecidedAt = &n, &c.Decided.By, &c.Decided.At
	}
	return p
}

func (r *Repository) Get(ctx context.Context, projectID, slug string) (*journal.Journal, error) {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return nil, journal.ErrNotFound
	}
	row, err := r.q.GetJournal(ctx, db.GetJournalParams{ProjectID: id, MapRef: mapRefPrefix + slug})
	var rows []db.ListJournalChangesRow
	if err == nil {
		rows, err = r.q.ListJournalChanges(ctx, row.ID)
	}
	if pgkit.IsNoRows(err) {
		return nil, journal.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("journal repo: get: %w", err)
	}
	j := &journal.Journal{
		ID: pgkit.UUIDString(row.ID), ProjectID: pgkit.UUIDString(row.ProjectID), Slug: strings.TrimPrefix(row.MapRef, mapRefPrefix),
		Source: row.Source, Changes: make([]journal.Change, 0, len(rows)), CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time,
	}
	for _, c := range rows {
		ch := journal.Change{N: int(c.N), At: c.ChangedAt, By: c.Author, Action: c.Action, Refs: c.Refs}
		if c.State != nil {
			ch.State = *c.State
		}
		if c.DecidedN != nil {
			ch.Decided = &journal.Decision{N: int(*c.DecidedN), By: *c.DecidedBy, At: *c.DecidedAt}
		}
		j.Changes = append(j.Changes, ch)
	}
	return j, nil
}

func (r *Repository) Heads(ctx context.Context, projectID string, slugs, pending []string) (map[string]journal.Head, error) {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return nil, journal.ErrNotFound
	}
	refs := make([]string, len(slugs))
	for i, slug := range slugs {
		refs[i] = mapRefPrefix + slug
	}
	rows, err := r.q.ListJournalHeads(ctx, db.ListJournalHeadsParams{ProjectID: id, MapRefs: refs, Pending: pending})
	if err != nil {
		return nil, fmt.Errorf("journal repo: heads: %w", err)
	}
	out := make(map[string]journal.Head, len(rows))
	for _, row := range rows {
		out[strings.TrimPrefix(row.MapRef, mapRefPrefix)] = journal.Head{
			Version: int(row.Version), At: row.LastAt, By: row.LastBy, Pending: int(row.Pending),
		}
	}
	return out, nil
}
