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
		if _, err := r.insert(ctx, id, mapRef, t); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) Insert(ctx context.Context, t *comment.Thread) error {
	id, err := pgkit.ParseUUID(t.ProjectID)
	if err != nil {
		return comment.ErrNotFound
	}
	row, err := r.insert(ctx, id, mapRefPrefix+t.Slug, t)
	if err != nil {
		return err
	}
	t.ID, t.CreatedAt, t.UpdatedAt = pgkit.UUIDString(row.ID), row.CreatedAt.Time, row.UpdatedAt.Time
	return nil
}

// insert — строка ветки t карты mapRef проекта: нет проекта — ErrNotFound.
func (r *Repository) insert(ctx context.Context, projectID pgtype.UUID, mapRef string, t *comment.Thread) (db.InsertThreadRow, error) {
	p, err := threadParams(projectID, mapRef, t)
	var row db.InsertThreadRow
	if err == nil {
		row, err = r.q.InsertThread(ctx, p)
	}
	if pgkit.IsForeignKeyViolation(err) {
		return row, comment.ErrNotFound
	}
	if err != nil {
		return row, fmt.Errorf("comment repo: insert comment %d: %w", t.N, err)
	}
	return row, nil
}

func (r *Repository) Update(ctx context.Context, t *comment.Thread) error {
	id, err := pgkit.ParseUUID(t.ID)
	if err != nil {
		return comment.ErrThreadNotFound
	}
	posts, err := json.Marshal(postRows(t.Posts))
	p := db.UpdateThreadParams{ID: id, Version: int32(t.Version), State: t.State, Posts: posts}
	p.ResolvedBy, p.ResolvedAt = stampColumns(t.Resolved)
	p.DeletedBy, p.DeletedAt = stampColumns(t.Deleted)
	var row db.UpdateThreadRow
	if err == nil {
		row, err = r.q.UpdateThread(ctx, p)
	}
	if pgkit.IsNoRows(err) {
		return comment.ErrThreadNotFound
	}
	if err != nil {
		return fmt.Errorf("comment repo: update comment %d: %w", t.N, err)
	}
	t.Version, t.UpdatedAt = int(row.Version), row.UpdatedAt.Time
	return nil
}

func (r *Repository) Request(ctx context.Context, projectID, slug, requestID string) (*comment.Request, error) {
	id, err := pgkit.ParseUUID(projectID)
	if err == nil {
		var request pgtype.UUID
		if request, err = pgkit.ParseUUID(requestID); err == nil {
			key := db.GetCommentRequestParams{ProjectID: id, MapRef: mapRefPrefix + slug, RequestID: request}
			return r.request(ctx, key, projectID, slug, requestID)
		}
	}
	// Проект или ключ не UUID — такого ключа в базе нет.
	return nil, nil
}

// request — ключ запроса key; ключа нет — nil.
func (r *Repository) request(
	ctx context.Context, key db.GetCommentRequestParams, projectID, slug, requestID string,
) (*comment.Request, error) {
	row, err := r.q.GetCommentRequest(ctx, key)
	if pgkit.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("comment repo: request: %w", err)
	}
	return &comment.Request{
		ThreadID: pgkit.UUIDString(row.ThreadID), ProjectID: projectID, Slug: slug, RequestID: requestID,
		PostN: int(row.PostN), Hash: row.BodyHash,
	}, nil
}

func (r *Repository) RecordRequest(ctx context.Context, req comment.Request) error {
	thread, err := pgkit.ParseUUID(req.ThreadID)
	if err != nil {
		return comment.ErrThreadNotFound
	}
	project, err := pgkit.ParseUUID(req.ProjectID)
	if err != nil {
		return comment.ErrNotFound
	}
	request, err := pgkit.ParseUUID(req.RequestID)
	if err != nil {
		return fmt.Errorf("comment repo: request id %q: %w", req.RequestID, err)
	}
	err = r.q.InsertCommentRequest(ctx, db.InsertCommentRequestParams{
		ThreadID: thread, ProjectID: project, MapRef: mapRefPrefix + req.Slug, RequestID: request,
		PostN: int32(req.PostN), BodyHash: req.Hash,
	})
	if err != nil {
		return fmt.Errorf("comment repo: request: %w", err)
	}
	return nil
}

func threadParams(projectID pgtype.UUID, mapRef string, t *comment.Thread) (db.InsertThreadParams, error) {
	posts, err := json.Marshal(postRows(t.Posts))
	p := db.InsertThreadParams{
		ProjectID: projectID, MapRef: mapRef, N: int32(t.N), Ref: t.Ref, Field: t.Field, State: t.State, Posts: posts,
		Version: int32(t.Version),
	}
	p.ResolvedBy, p.ResolvedAt = stampColumns(t.Resolved)
	p.DeletedBy, p.DeletedAt = stampColumns(t.Deleted)
	return p, err
}

// stampColumns — пара колонок отметки: её нет — NULL.
func stampColumns(s *comment.Stamp) (*string, *string) {
	if s == nil {
		return nil, nil
	}
	return &s.By, &s.At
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
