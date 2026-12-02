package exchange

import (
	"context"
	"slices"

	"git.stit.tech/stit-core-app/backend/pkg/paging"
)

// ListMapChanges — лист правок карты slug проекта по отбору filter страницей page: журнал в базе как есть, со
// счётчиками всего журнала. Нет проекта — ErrNotFound, нет карты — ErrMapNotFound.
func (uc *Usecase) ListMapChanges(ctx context.Context, projectID, slug string, filter ChangeFilter, page paging.Page) (*MapChanges, error) {
	if err := uc.authorizeRead(ctx); err != nil {
		return nil, err
	}
	folders, err := uc.d.Folders.List(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(folders, func(f Folder) bool { return f.Slug == slug }) {
		return nil, ErrMapNotFound
	}
	return uc.d.Journal.List(ctx, projectID, slug, filter, page)
}
