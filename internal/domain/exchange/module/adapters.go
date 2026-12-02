package module

import (
	"context"
	"errors"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
)

// projectAdapter — порты exchange к домену project (Strategy, Folders).
type projectAdapter struct {
	projects *project.Trusted
}

func newProjectAdapter(p *project.Trusted) *projectAdapter { return &projectAdapter{projects: p} }

func (a *projectAdapter) Maps(ctx context.Context, projectID string) ([]string, error) {
	slugs, err := a.projects.ListMaps(ctx, projectID)
	if err != nil {
		return nil, mapProjectErr(err)
	}
	return slugs, nil
}

func (a *projectAdapter) Files(ctx context.Context, projectID, slug string) ([]exchange.File, error) {
	files, err := a.projects.ReadMap(ctx, projectID, slug)
	if err != nil {
		return nil, mapProjectErr(err)
	}
	out := make([]exchange.File, len(files))
	for i, f := range files {
		out[i] = exchange.File{Name: f.Name, Data: f.Data, Absent: f.Absent}
	}
	return out, nil
}

func (a *projectAdapter) Check(ctx context.Context, projectID, slug string) ([]exchange.Finding, error) {
	found, err := a.projects.CheckMap(ctx, projectID, slug)
	out := make([]exchange.Finding, len(found))
	for i, f := range found {
		out[i] = exchange.Finding{Code: f.Code, Severity: f.Severity, Message: f.Message, File: f.File}
	}
	return out, mapProjectErr(err)
}

func (a *projectAdapter) Loaded(ctx context.Context, projectID string) ([]string, error) {
	folders, err := a.projects.ListMapFolders(ctx, projectID)
	if err != nil {
		return nil, mapProjectErr(err)
	}
	out := make([]string, len(folders))
	for i, f := range folders {
		out[i] = f.Slug
	}
	return out, nil
}

func (a *projectAdapter) List(ctx context.Context, projectID string) ([]exchange.Folder, error) {
	folders, err := a.projects.ListMapFolders(ctx, projectID)
	if err != nil {
		return nil, mapProjectErr(err)
	}
	out := make([]exchange.Folder, len(folders))
	for i, f := range folders {
		out[i] = exchange.Folder{Slug: f.Slug, Access: string(f.Access), ReadOnlyReason: f.ReadOnlyReason, Sync: string(f.Sync)}
		if f.Loaded != nil {
			out[i].Loaded = &exchange.Stamp{By: f.Loaded.By, At: f.Loaded.At}
		}
	}
	return out, nil
}

// Record — новая папка и загрузка её файлов: оба шага в транзакции вызывающего.
func (a *projectAdapter) Record(ctx context.Context, projectID, slug string, files []exchange.File, stamp exchange.Stamp) error {
	disk := make([]project.MapFile, len(files))
	for i, f := range files {
		disk[i] = project.MapFile{Name: f.Name, Data: f.Data, Absent: f.Absent}
	}
	_, err := a.projects.RecordMapFolderSync(ctx, project.RecordMapFolderSyncInput{
		ProjectID: projectID, Slug: slug, Outcome: project.OutcomeNew, Access: project.AccessEditable,
	})
	if err == nil {
		_, err = a.projects.RecordMapFolderSync(ctx, project.RecordMapFolderSyncInput{
			ProjectID: projectID, Slug: slug, Outcome: project.OutcomeLoaded, Files: project.Fingerprints(disk),
			Stamp: project.LoadStamp{By: stamp.By, At: stamp.At},
		})
	}
	return mapProjectErr(err)
}

// mapProjectErr переводит каждую ошибку project.Trusted в ошибку exchange: sentinel'ов project потребитель не видит.
func mapProjectErr(err error) error {
	switch {
	case errors.Is(err, project.ErrNotFound):
		return exchange.ErrNotFound
	case errors.Is(err, project.ErrStrategyUnavailable), errors.Is(err, project.ErrOutsideProjects),
		errors.Is(err, project.ErrStrategyNotFound):
		return exchange.ErrStrategyUnavailable
	case errors.Is(err, project.ErrFormatVersionMismatch):
		return exchange.ErrFormatVersionMismatch
	case errors.Is(err, project.ErrLayerCheckFailed):
		return exchange.ErrLayerCheckFailed
	case errors.Is(err, project.ErrLayerUtilityFailed):
		return exchange.ErrLayerUtilityFailed
	case errors.Is(err, project.ErrUnreadableMapFile), errors.Is(err, project.ErrInvalidMapFolder):
		return exchange.ErrInvalidMapFiles
	case errors.Is(err, project.ErrConcurrentUpdate):
		return exchange.ErrFilesChanged
	}
	return err
}

// mapsAdapter — порты exchange к домену xpm (MapRestorer, MapReader).
type mapsAdapter struct {
	maps *xpm.Trusted
}

func newMapsAdapter(m *xpm.Trusted) *mapsAdapter { return &mapsAdapter{maps: m} }

func (a *mapsAdapter) RestoreMap(ctx context.Context, projectID, slug string, source []byte) error {
	_, err := a.maps.RestoreMap(ctx, projectID, slug, source)
	switch {
	case errors.Is(err, xpm.ErrInvalidMap), errors.Is(err, xpm.ErrBrokenReference):
		return exchange.ErrInvalidMapFiles
	case errors.Is(err, xpm.ErrFormatVersionMismatch):
		return exchange.ErrFormatVersionMismatch
	case errors.Is(err, xpm.ErrNotFound):
		return exchange.ErrNotFound
	}
	return err
}

func (a *mapsAdapter) Map(ctx context.Context, projectID, slug string) (*exchange.Map, error) {
	m, err := a.maps.Map(ctx, projectID, slug)
	if errors.Is(err, xpm.ErrNotFound) {
		return nil, exchange.ErrMapNotFound
	}
	if err != nil {
		return nil, err
	}
	return &exchange.Map{Name: m.Name, Status: m.Status, Source: m.Source, Order: exchange.Order{
		Stages: m.Order.Stages, Channels: m.Order.Channels, Nodes: m.Order.Nodes, Zones: m.Order.Zones, Corridors: m.Order.Corridors,
	}}, nil
}

// journalsAdapter — порты exchange к домену journal (JournalRestorer, JournalReader).
type journalsAdapter struct {
	journals *journal.Trusted
}

func newJournalsAdapter(j *journal.Trusted) *journalsAdapter { return &journalsAdapter{journals: j} }

func (a *journalsAdapter) RestoreJournal(ctx context.Context, projectID, slug string, source []byte) error {
	_, err := a.journals.RestoreJournal(ctx, projectID, slug, source)
	switch {
	case errors.Is(err, journal.ErrInvalidJournal):
		return exchange.ErrInvalidMapFiles
	case errors.Is(err, journal.ErrFormatVersionMismatch):
		return exchange.ErrFormatVersionMismatch
	case errors.Is(err, journal.ErrNotFound):
		return exchange.ErrNotFound
	}
	return err
}

func (a *journalsAdapter) Journal(ctx context.Context, projectID, slug string) (*exchange.Journal, error) {
	j, err := a.journals.Journal(ctx, projectID, slug)
	if errors.Is(err, journal.ErrNotFound) {
		return nil, exchange.ErrMapNotFound
	}
	if err != nil {
		return nil, err
	}
	out := &exchange.Journal{Version: j.Version(), Pending: []exchange.Change{}, Locked: j.Locked()}
	for _, c := range j.Pending() {
		out.Pending = append(out.Pending, exchange.Change{N: c.N, At: c.At, By: c.By, Action: c.Action, State: c.State, Refs: c.Refs})
	}
	return out, nil
}
