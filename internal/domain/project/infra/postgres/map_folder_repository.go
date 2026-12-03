package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/project/infra/postgres/db"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

// mapRefPrefix — адрес карты целиком без slug: колонка map_ref хранит адрес по канону слоёв методов.
const mapRefPrefix = "xpm:map:"

type MapFolderRepository struct {
	q *db.Queries
}

func NewMapFolderRepository(database *pgkit.DB) project.MapFolderRepository {
	return &MapFolderRepository{q: db.New(database)}
}

func (r *MapFolderRepository) Insert(ctx context.Context, f *project.MapFolder) error {
	projectID, err := pgkit.ParseUUID(f.ProjectID)
	if err != nil {
		return project.ErrNotFound
	}
	names, hashes := fileColumns(f.Files)
	row, err := r.q.InsertMapFolder(ctx, db.InsertMapFolderParams{
		ProjectID: projectID, MapRef: f.Ref(), Access: string(f.Access), ReadOnlyReason: f.ReadOnlyReason,
		FileNames: names, FileHashes: hashes, Sync: string(f.Sync),
	})
	switch {
	case pgkit.IsForeignKeyViolation(err):
		return project.ErrNotFound
	case pgkit.IsUniqueViolation(err):
		return project.ErrConcurrentUpdate
	case err != nil:
		return fmt.Errorf("map folder repo: insert: %w", err)
	}
	f.ID = pgkit.UUIDString(row.ID)
	f.CreatedAt, f.UpdatedAt = row.CreatedAt.Time, row.UpdatedAt.Time
	return nil
}

func (r *MapFolderRepository) GetForUpdate(ctx context.Context, projectID, slug string) (*project.MapFolder, error) {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return nil, project.ErrNotFound
	}
	row, err := r.q.GetMapFolderForUpdate(ctx, db.GetMapFolderForUpdateParams{ProjectID: id, MapRef: mapRefPrefix + slug})
	if pgkit.IsNoRows(err) {
		return nil, project.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("map folder repo: get for update: %w", err)
	}
	return rowToFolder(row), nil
}

func (r *MapFolderRepository) List(ctx context.Context, projectID string) ([]*project.MapFolder, error) {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return nil, project.ErrNotFound
	}
	rows, err := r.q.ListMapFolders(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("map folder repo: list: %w", err)
	}
	out := make([]*project.MapFolder, 0, len(rows))
	for _, row := range rows {
		out = append(out, rowToFolder(row))
	}
	return out, nil
}

func (r *MapFolderRepository) ListBehind(ctx context.Context) ([]*project.MapFolder, error) {
	rows, err := r.q.ListBehindMapFolders(ctx)
	if err != nil {
		return nil, fmt.Errorf("map folder repo: list behind: %w", err)
	}
	out := make([]*project.MapFolder, 0, len(rows))
	for _, row := range rows {
		out = append(out, rowToFolder(row))
	}
	return out, nil
}

func (r *MapFolderRepository) Delete(ctx context.Context, projectID, slug string) error {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return project.ErrNotFound
	}
	if err := r.q.DeleteMapFolder(ctx, db.DeleteMapFolderParams{ProjectID: id, MapRef: mapRefPrefix + slug}); err != nil {
		return fmt.Errorf("map folder repo: delete: %w", err)
	}
	return nil
}

func (r *MapFolderRepository) ListAll(ctx context.Context) ([]*project.MapFolder, error) {
	rows, err := r.q.ListAllMapFolders(ctx)
	if err != nil {
		return nil, fmt.Errorf("map folder repo: list all: %w", err)
	}
	out := make([]*project.MapFolder, 0, len(rows))
	for _, row := range rows {
		out = append(out, rowToFolder(row))
	}
	return out, nil
}

func rowToFolder(row db.MapFolder) *project.MapFolder {
	f := &project.MapFolder{
		ID: pgkit.UUIDString(row.ID), ProjectID: pgkit.UUIDString(row.ProjectID), Slug: strings.TrimPrefix(row.MapRef, mapRefPrefix),
		Access: project.Access(row.Access), ReadOnlyReason: row.ReadOnlyReason, Files: make([]project.Fingerprint, len(row.FileNames)),
		Revision: int(row.Revision), WrittenRevision: int(row.WrittenRevision), Sync: project.Sync(row.Sync),
		CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time,
	}
	for i, name := range row.FileNames {
		f.Files[i] = project.Fingerprint{Name: name, SHA256: row.FileHashes[i]}
	}
	if row.LoadedBy != nil {
		f.Loaded = &project.LoadStamp{By: *row.LoadedBy, At: row.LoadedAt.Time}
	}
	if row.WrittenAt.Valid {
		f.WrittenAt = &row.WrittenAt.Time
	}
	return f
}

func (r *MapFolderRepository) Update(ctx context.Context, f *project.MapFolder) error {
	id, err := pgkit.ParseUUID(f.ID)
	if err != nil {
		return fmt.Errorf("map folder repo: update: %w", err)
	}
	names, hashes := fileColumns(f.Files)
	params := db.UpdateMapFolderParams{
		ID: id, FileNames: names, FileHashes: hashes, Revision: int32(f.Revision), WrittenRevision: int32(f.WrittenRevision),
		Sync: string(f.Sync),
	}
	if f.Loaded != nil {
		params.LoadedBy, params.LoadedAt = &f.Loaded.By, pgtype.Timestamptz{Time: f.Loaded.At, Valid: true}
	}
	if f.WrittenAt != nil {
		params.WrittenAt = pgtype.Timestamptz{Time: *f.WrittenAt, Valid: true}
	}
	updatedAt, err := r.q.UpdateMapFolder(ctx, params)
	if pgkit.IsNoRows(err) {
		return project.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("map folder repo: update: %w", err)
	}
	f.UpdatedAt = updatedAt.Time
	return nil
}

// fileColumns — отпечатки двумя массивами одной длины: имена и хэши; не nil — pgx пишет nil-срез как NULL.
func fileColumns(files []project.Fingerprint) ([]string, []string) {
	names, hashes := make([]string, 0, len(files)), make([]string, 0, len(files))
	for _, f := range files {
		names, hashes = append(names, f.Name), append(hashes, f.SHA256)
	}
	return names, hashes
}
