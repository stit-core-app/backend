package module

import (
	"context"
	"errors"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
)

// journalsAdapter — порт project к домену journal (MapJournals): журналы карт для сводки в перечне проектов.
type journalsAdapter struct {
	journals *journal.Trusted
}

// Heads — журналы карт slugs проекта по slug: время последней правки и число неразобранных. ID проекта не по форме —
// журналов у него нет.
func (a journalsAdapter) Heads(ctx context.Context, projectID string, slugs []string) (map[string]project.JournalHead, error) {
	heads, err := a.journals.Heads(ctx, projectID, slugs)
	if errors.Is(err, journal.ErrNotFound) {
		return map[string]project.JournalHead{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make(map[string]project.JournalHead, len(heads))
	for slug, h := range heads {
		out[slug] = project.JournalHead{At: h.At, Pending: h.Pending}
	}
	return out, nil
}
