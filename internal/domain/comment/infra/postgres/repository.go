package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"git.stit.tech/stit-core-app/backend/internal/domain/comment"
	"git.stit.tech/stit-core-app/backend/internal/domain/comment/infra/postgres/db"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

// mapRefPrefix — адрес карты целиком без slug: колонка map_ref хранит адрес по канону слоёв методов.
const mapRefPrefix = "xpm:map:"

type Repository struct {
	q *db.Queries
}

func NewRepository(database *pgkit.DB) comment.ThreadRepository {
	return &Repository{q: db.New(database)}
}

func (r *Repository) Replace(ctx context.Context, projectID, slug string, threads []*comment.Thread) error {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return comment.ErrNotFound
	}
	mapRef := mapRefPrefix + slug
	if err := r.q.DeleteMapThreads(ctx, db.DeleteMapThreadsParams{ProjectID: id, MapRef: mapRef}); err != nil {
		return fmt.Errorf("comment repo: replace: %w", err)
	}
	for _, t := range threads {
		p, err := threadParams(id, mapRef, t)
		if err == nil {
			err = r.q.InsertThread(ctx, p)
		}
		if pgkit.IsForeignKeyViolation(err) {
			return comment.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("comment repo: insert comment %d: %w", t.N, err)
		}
	}
	return nil
}

func threadParams(projectID pgtype.UUID, mapRef string, t *comment.Thread) (db.InsertThreadParams, error) {
	posts, err := json.Marshal(postRows(t.Posts))
	p := db.InsertThreadParams{
		ProjectID: projectID, MapRef: mapRef, N: int32(t.N), Ref: t.Ref, Field: t.Field, State: t.State, Posts: posts,
		Version: int32(t.Version),
	}
	if t.Resolved != nil {
		p.ResolvedBy, p.ResolvedAt = &t.Resolved.By, &t.Resolved.At
	}
	if t.Deleted != nil {
		p.DeletedBy, p.DeletedAt = &t.Deleted.By, &t.Deleted.At
	}
	return p, err
}

func (r *Repository) List(ctx context.Context, projectID, slug string) ([]*comment.Thread, error) {
	id, err := pgkit.ParseUUID(projectID)
	if err == nil {
		return r.list(ctx, id, projectID, slug)
	}
	// ID проекта не UUID — веток такого проекта в базе нет.
	return []*comment.Thread{}, nil
}

// list — ветки карты slug проекта id, и удалённые, по номеру.
func (r *Repository) list(ctx context.Context, id pgtype.UUID, projectID, slug string) ([]*comment.Thread, error) {
	rows, err := r.q.ListMapThreads(ctx, db.ListMapThreadsParams{ProjectID: id, MapRef: mapRefPrefix + slug})
	if err != nil {
		return nil, fmt.Errorf("comment repo: list: %w", err)
	}
	out := make([]*comment.Thread, 0, len(rows))
	for _, row := range rows {
		var posts []postRow
		if err := json.Unmarshal(row.Posts, &posts); err != nil {
			return nil, fmt.Errorf("comment repo: comment %d: posts: %w", row.N, err)
		}
		t := &comment.Thread{
			ID: pgkit.UUIDString(row.ID), ProjectID: projectID, Slug: slug,
			N: int(row.N), Ref: row.Ref, Field: row.Field, State: row.State, Posts: make([]comment.Post, len(posts)),
			Version: int(row.Version), CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time,
		}
		for i, p := range posts {
			t.Posts[i] = comment.Post(p)
		}
		t.Resolved, t.Deleted = stampOf(row.ResolvedBy, row.ResolvedAt), stampOf(row.DeletedBy, row.DeletedAt)
		out = append(out, t)
	}
	return out, nil
}

// postRow — запись ветки в колонке posts.
type postRow struct {
	By   string `json:"by"`
	At   string `json:"at"`
	Text string `json:"text"`
}

func postRows(posts []comment.Post) []postRow {
	out := make([]postRow, len(posts))
	for i, p := range posts {
		out[i] = postRow(p)
	}
	return out
}

// stampOf — отметка из пары колонок; их нет — nil.
func stampOf(by, at *string) *comment.Stamp {
	if by == nil || at == nil {
		return nil
	}
	return &comment.Stamp{By: *by, At: *at}
}
