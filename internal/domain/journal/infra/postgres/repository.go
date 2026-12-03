package postgres

import (
	"context"
	"encoding/json"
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
	if err == nil {
		err = r.insertChanges(ctx, row.ID, j.Changes)
	}
	if err != nil {
		return fmt.Errorf("journal repo: save changes: %w", err)
	}
	j.ID = pgkit.UUIDString(row.ID)
	j.CreatedAt, j.UpdatedAt = row.CreatedAt.Time, row.UpdatedAt.Time
	return nil
}

func (r *Repository) insertChanges(ctx context.Context, journalID pgtype.UUID, changes []journal.Change) error {
	for _, c := range changes {
		p, err := changeParams(journalID, c)
		if err == nil {
			err = r.q.InsertJournalChange(ctx, p)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func changeParams(journalID pgtype.UUID, c journal.Change) (db.InsertJournalChangeParams, error) {
	items, err := itemsColumn(c.Items)
	p := db.InsertJournalChangeParams{
		JournalID: journalID, N: int32(c.N), ChangedAt: c.At, Author: c.By, Action: c.Action, Refs: c.Refs, Items: items,
	}
	p.State, p.DecidedN, p.DecidedBy, p.DecidedAt = decision(c)
	return p, err
}

// decision — статус правки c и её разбор (номер, автор, время) в колонках: нет — NULL.
func decision(c journal.Change) (*string, *int32, *string, *string) {
	var state *string
	if c.State != "" {
		state = &c.State
	}
	if c.Decided == nil {
		return state, nil, nil, nil
	}
	n := int32(c.Decided.N)
	return state, &n, &c.Decided.By, &c.Decided.At
}

func (r *Repository) Get(ctx context.Context, projectID, slug string) (*journal.Journal, error) {
	return r.get(ctx, projectID, slug, false)
}

func (r *Repository) GetForUpdate(ctx context.Context, projectID, slug string) (*journal.Journal, error) {
	return r.get(ctx, projectID, slug, true)
}

func (r *Repository) get(ctx context.Context, projectID, slug string, lock bool) (*journal.Journal, error) {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return nil, journal.ErrNotFound
	}
	key := db.GetJournalParams{ProjectID: id, MapRef: mapRefPrefix + slug}
	var row db.Journal
	if lock {
		row, err = r.q.GetJournalForUpdate(ctx, db.GetJournalForUpdateParams(key))
	} else {
		row, err = r.q.GetJournal(ctx, key)
	}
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
		if ch.Items, err = itemsOf(c.Items); err != nil {
			return nil, fmt.Errorf("journal repo: change %d items: %w", c.N, err)
		}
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

func (r *Repository) Request(ctx context.Context, journalID, requestID string) (int, string, error) {
	id, err := pgkit.ParseUUID(journalID)
	if err != nil {
		return 0, "", journal.ErrNotFound
	}
	request, err := pgkit.ParseUUID(requestID)
	if err != nil {
		return 0, "", journal.ErrNotFound
	}
	row, err := r.q.GetJournalRequest(ctx, db.GetJournalRequestParams{JournalID: id, RequestID: request})
	if pgkit.IsNoRows(err) {
		return 0, "", journal.ErrNotFound
	}
	if err != nil {
		return 0, "", fmt.Errorf("journal repo: request: %w", err)
	}
	return int(row.N), row.BodyHash, nil
}

func (r *Repository) ProjectRequest(ctx context.Context, projectID, requestID string) (string, int, string, error) {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return "", 0, "", journal.ErrNotFound
	}
	request, err := pgkit.ParseUUID(requestID)
	if err != nil {
		return "", 0, "", journal.ErrNotFound
	}
	row, err := r.q.GetProjectRequest(ctx, db.GetProjectRequestParams{ProjectID: id, RequestID: request})
	if pgkit.IsNoRows(err) {
		return "", 0, "", journal.ErrNotFound
	}
	if err != nil {
		return "", 0, "", fmt.Errorf("journal repo: project request: %w", err)
	}
	return strings.TrimPrefix(row.MapRef, mapRefPrefix), int(row.N), row.BodyHash, nil
}

func (r *Repository) Append(ctx context.Context, j *journal.Journal, changes []journal.Change, requestID, hash string) error {
	id, err := pgkit.ParseUUID(j.ID)
	if err != nil {
		return fmt.Errorf("journal repo: append: journal id: %w", err)
	}
	updated, err := r.q.UpdateJournalSource(ctx, db.UpdateJournalSourceParams{ID: id, Source: j.Source})
	if err == nil {
		err = r.insertChanges(ctx, id, changes)
	}
	if err == nil && requestID != "" {
		err = r.insertRequest(ctx, id, requestID, changes[len(changes)-1].N, hash)
	}
	if err != nil {
		return fmt.Errorf("journal repo: append: %w", err)
	}
	j.UpdatedAt = updated.Time
	return nil
}

// SetDecided пишет статус и разбор правки c журнала journalID.
func (r *Repository) SetDecided(ctx context.Context, journalID string, c journal.Change) error {
	id, err := pgkit.ParseUUID(journalID)
	if err != nil {
		return fmt.Errorf("journal repo: set decided: journal id: %w", err)
	}
	p := db.SetJournalChangeDecidedParams{JournalID: id, N: int32(c.N)}
	p.State, p.DecidedN, p.DecidedBy, p.DecidedAt = decision(c)
	if err := r.q.SetJournalChangeDecided(ctx, p); err != nil {
		return fmt.Errorf("journal repo: set decided: %w", err)
	}
	return nil
}

func (r *Repository) insertRequest(ctx context.Context, journalID pgtype.UUID, requestID string, n int, hash string) error {
	request, err := pgkit.ParseUUID(requestID)
	if err != nil {
		return fmt.Errorf("request id: %w", err)
	}
	return r.q.InsertJournalRequest(ctx, db.InsertJournalRequestParams{JournalID: journalID, RequestID: request, N: int32(n), BodyHash: hash})
}

// itemRow — элемент правки в колонке items: ключи — контракт хранения; before и after — JSON значения, нет ключа — нет
// значения.
type itemRow struct {
	Ref    string          `json:"ref"`
	Field  string          `json:"field,omitempty"`
	Op     string          `json:"op"`
	Before json.RawMessage `json:"before,omitempty"`
	After  json.RawMessage `json:"after,omitempty"`
}

func itemsColumn(items []journal.Item) ([]byte, error) {
	rows := make([]itemRow, 0, len(items))
	for _, it := range items {
		rows = append(rows, itemRow(it))
	}
	return json.Marshal(rows)
}

func itemsOf(column []byte) ([]journal.Item, error) {
	var rows []itemRow
	if err := json.Unmarshal(column, &rows); err != nil {
		return nil, err
	}
	items := make([]journal.Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, journal.Item(row))
	}
	return items, nil
}

func (r *Repository) Delete(ctx context.Context, projectID, slug string) error {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return journal.ErrNotFound
	}
	if err := r.q.DeleteJournal(ctx, db.DeleteJournalParams{ProjectID: id, MapRef: mapRefPrefix + slug}); err != nil {
		return fmt.Errorf("journal repo: delete: %w", err)
	}
	return nil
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
