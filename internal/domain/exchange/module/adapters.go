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

// mapsAdapter — порт exchange к домену xpm (MapRestorer).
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

// journalsAdapter — порт exchange к домену journal (JournalRestorer).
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
