package exchange

import (
	"context"
	"slices"
)

// ListMapComments — ветки комментариев карты slug проекта по отбору filter со счётчиками всех её веток: сначала
// открытые, потом решённые, внутри — по номеру; ветка элемента, которого на карте нет, отмечена. Только чтение; карты
// нет — ErrMapNotFound.
func (uc *Usecase) ListMapComments(ctx context.Context, projectID, slug string, filter CommentFilter) (*MapComments, error) {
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
	j, err := uc.d.Journal.Journal(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	refs, err := uc.d.MapRead.Refs(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	out, err := uc.d.Threads.Comments(ctx, projectID, slug, filter)
	if err != nil {
		return nil, err
	}
	for i := range out.Threads {
		out.Threads[i].Removed = removed(out.Threads[i].Ref, slug, refs, j.Locked)
	}
	return out, nil
}
