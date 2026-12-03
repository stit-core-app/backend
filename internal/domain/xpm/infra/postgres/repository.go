package postgres

import (
	"context"
	"fmt"
	"strings"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/postgres/db"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

// mapRefPrefix — адрес карты целиком без slug: колонка map_ref хранит адрес по канону слоёв методов.
const mapRefPrefix = "xpm:map:"

type Repository struct {
	q *db.Queries
}

func NewRepository(database *pgkit.DB) xpm.MapRepository {
	return &Repository{q: db.New(database)}
}

func (r *Repository) Save(ctx context.Context, m *xpm.Map) error {
	projectID, err := pgkit.ParseUUID(m.ProjectID)
	if err != nil {
		return xpm.ErrNotFound
	}
	row, err := r.q.SaveMap(ctx, db.SaveMapParams{
		ProjectID: projectID, MapRef: m.Ref(), Name: m.Name, Status: m.Status, Source: m.Source,
		StagesOrder: m.Order.Stages, ChannelsOrder: m.Order.Channels, NodesOrder: m.Order.Nodes, ZonesOrder: m.Order.Zones,
		CorridorsOrder: m.Order.Corridors,
	})
	if pgkit.IsForeignKeyViolation(err) {
		return xpm.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("xpm repo: save: %w", err)
	}
	m.ID = pgkit.UUIDString(row.ID)
	m.CreatedAt, m.UpdatedAt = row.CreatedAt.Time, row.UpdatedAt.Time
	return nil
}

func (r *Repository) Get(ctx context.Context, projectID, slug string) (*xpm.Map, error) {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return nil, xpm.ErrNotFound
	}
	row, err := r.q.GetMap(ctx, db.GetMapParams{ProjectID: id, MapRef: mapRefPrefix + slug})
	if pgkit.IsNoRows(err) {
		return nil, xpm.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("xpm repo: get: %w", err)
	}
	return &xpm.Map{
		ID: pgkit.UUIDString(row.ID), ProjectID: pgkit.UUIDString(row.ProjectID), Slug: strings.TrimPrefix(row.MapRef, mapRefPrefix),
		Name: row.Name, Status: row.Status, Source: row.Source,
		Order: xpm.ListOrder{
			Stages: row.StagesOrder, Channels: row.ChannelsOrder, Nodes: row.NodesOrder, Zones: row.ZonesOrder,
			Corridors: row.CorridorsOrder,
		},
		CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time,
	}, nil
}

func (r *Repository) Delete(ctx context.Context, projectID, slug string) error {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return xpm.ErrNotFound
	}
	if err := r.q.DeleteMap(ctx, db.DeleteMapParams{ProjectID: id, MapRef: mapRefPrefix + slug}); err != nil {
		return fmt.Errorf("xpm repo: delete: %w", err)
	}
	return nil
}

func (r *Repository) Heads(ctx context.Context, projectID string, slugs []string) ([]*xpm.Map, error) {
	id, err := pgkit.ParseUUID(projectID)
	if err != nil {
		return nil, xpm.ErrNotFound
	}
	refs := make([]string, len(slugs))
	for i, slug := range slugs {
		refs[i] = mapRefPrefix + slug
	}
	rows, err := r.q.ListMapHeads(ctx, db.ListMapHeadsParams{ProjectID: id, MapRefs: refs})
	if err != nil {
		return nil, fmt.Errorf("xpm repo: heads: %w", err)
	}
	out := make([]*xpm.Map, len(rows))
	for i, row := range rows {
		out[i] = &xpm.Map{
			ProjectID: projectID, Slug: strings.TrimPrefix(row.MapRef, mapRefPrefix), Name: row.Name, Status: row.Status,
			Source: row.Source,
		}
	}
	return out, nil
}
