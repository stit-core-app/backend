package module

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/domain/user"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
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

func (a *projectAdapter) Check(ctx context.Context, projectID, slug string) ([]exchange.Finding, []exchange.File, error) {
	found, files, err := a.projects.CheckMap(ctx, projectID, slug)
	out := findings(found)
	if err != nil {
		return out, nil, mapProjectErr(err)
	}
	read := make([]exchange.File, len(files))
	for i, f := range files {
		read[i] = exchange.File{Name: f.Name, Data: f.Data, Absent: f.Absent}
	}
	return out, read, nil
}

func (a *projectAdapter) Rules(ctx context.Context, projectID string) ([]exchange.Rule, error) {
	rules, err := a.projects.CheckRules(ctx, projectID)
	if err != nil {
		return nil, mapProjectErr(err)
	}
	out := make([]exchange.Rule, len(rules))
	for i, r := range rules {
		out[i] = exchange.Rule(r)
	}
	return out, nil
}

// CheckEdit — итог правки на снимке форка: находки и отказ проверки.
func (a *projectAdapter) CheckEdit(ctx context.Context, projectID, slug string, source, changes []byte) ([]exchange.Finding, error) {
	found, err := a.projects.CheckMapEdit(ctx, projectID, slug, source, changes)
	return findings(found), checkEditErr(err)
}

// checkEditErr — отказ проверки правки: ошибки утилиты в карте после правки — ErrEditCheckFailed, остальное — как у
// загрузки.
func checkEditErr(err error) error {
	if errors.Is(err, project.ErrLayerCheckFailed) {
		return exchange.ErrEditCheckFailed
	}
	return mapProjectErr(err)
}

// findings — находки утилиты в типах exchange.
func findings(found []project.Finding) []exchange.Finding {
	out := make([]exchange.Finding, len(found))
	for i, f := range found {
		out[i] = exchange.Finding{Code: f.Code, Severity: f.Severity, Message: f.Message, File: f.File, Ref: f.Ref, Field: f.Field}
	}
	return out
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
		out[i] = folderOf(f)
	}
	return out, nil
}

// folderOf — папка карты project в типах exchange.
func folderOf(f *project.MapFolder) exchange.Folder {
	out := exchange.Folder{
		Slug: f.Slug, Access: string(f.Access), ReadOnlyReason: f.ReadOnlyReason, Sync: string(f.Sync), WrittenAt: f.WrittenAt,
		FilesWrite: string(f.FilesWrite), WrittenRevision: f.WrittenRevision,
	}
	if f.Loaded != nil {
		out.Loaded = &exchange.Stamp{By: f.Loaded.By, At: f.Loaded.At}
	}
	return out
}

// Record — новая папка и загрузка её файлов: оба шага в транзакции вызывающего.
func (a *projectAdapter) Record(ctx context.Context, projectID, slug string, files []exchange.File, stamp exchange.Stamp) error {
	_, err := a.projects.RecordMapFolderSync(ctx, project.RecordMapFolderSyncInput{
		ProjectID: projectID, Slug: slug, Outcome: project.OutcomeNew, Access: project.AccessEditable,
	})
	if err == nil {
		err = a.Reload(ctx, projectID, slug, files, stamp)
	}
	return mapProjectErr(err)
}

// Reload — папка карты запоминает загруженные файлы: их отпечатки и новую отметку загрузки, в транзакции вызывающего.
func (a *projectAdapter) Reload(ctx context.Context, projectID, slug string, files []exchange.File, stamp exchange.Stamp) error {
	disk := make([]project.MapFile, len(files))
	for i, f := range files {
		disk[i] = project.MapFile{Name: f.Name, Data: f.Data, Absent: f.Absent}
	}
	_, err := a.projects.RecordMapFolderSync(ctx, project.RecordMapFolderSyncInput{
		ProjectID: projectID, Slug: slug, Outcome: project.OutcomeLoaded, Files: project.Fingerprints(disk),
		Stamp: project.LoadStamp{By: stamp.By, At: stamp.At},
	})
	return mapProjectErr(err)
}

// Create — папка новой карты в транзакции вызывающего: её файлы отстают от базы до шага после записи.
func (a *projectAdapter) Create(ctx context.Context, projectID, slug string) error {
	_, err := a.projects.CreateMapFolder(ctx, projectID, slug)
	return mapProjectErr(err)
}

// BeginWrite — запись в карту под замком папки в транзакции вызывающего: отметка последней загрузки, nil — загрузки не
// было.
func (a *projectAdapter) BeginWrite(ctx context.Context, projectID, slug string, seen *time.Time, files exchange.MapExport) (*exchange.Stamp, error) {
	f, err := a.projects.BeginMapWrite(ctx, writeInput(projectID, slug, files, time.Time{}), seen)
	if err != nil {
		return nil, mapWriteErr(err)
	}
	if f.Loaded == nil {
		return nil, nil
	}
	return &exchange.Stamp{By: f.Loaded.By, At: f.Loaded.At}, nil
}

// BeginFilesWrite — папка карты под замком в транзакции вызывающего: true — файлы отстают от базы.
func (a *projectAdapter) BeginFilesWrite(ctx context.Context, projectID, slug string) (bool, error) {
	behind, err := a.projects.BeginMapFilesWrite(ctx, projectID, slug)
	return behind, mapWriteErr(err)
}

// WriteFiles — файлы карты из базы в папку проекта в транзакции вызывающего: false — файлы изменены мимо приложения.
func (a *projectAdapter) WriteFiles(ctx context.Context, projectID, slug string, files exchange.MapExport, at time.Time) (bool, error) {
	written, err := a.projects.WriteMapFiles(ctx, writeInput(projectID, slug, files, at))
	return written, mapWriteErr(err)
}

// writeInput — файлы карты из базы для записи в папку проекта в момент at.
func writeInput(projectID, slug string, files exchange.MapExport, at time.Time) project.WriteMapFilesInput {
	return project.WriteMapFilesInput{
		ProjectID: projectID, Slug: slug, Source: files.Source, Changes: files.Changes, Comments: files.Comments,
		Findings: files.Findings, At: at,
	}
}

// MergeFindings — прогон аудита, слитый с находками карты помощником общей проверки; отказ помощника —
// ErrFindingInvalid с его словами.
func (a *projectAdapter) MergeFindings(ctx context.Context, projectID, slug string, source, findings, run []byte) (*exchange.MergedFindings, error) {
	m, err := a.projects.MergeMapFindings(ctx, projectID, slug, source, findings, run)
	if err != nil {
		return nil, mergeErr(err)
	}
	return &exchange.MergedFindings{
		File: m.File, Added: findingKeys(m.Added), Updated: findingKeys(m.Updated), Removed: findingKeys(m.Removed),
		Report: findingKeys(m.Report), Taken: findingKeys(m.Taken), Neighbor: findingKeys(m.Neighbor), Lost: findingKeys(m.Lost),
	}, nil
}

// mergeErr — отказ слияния прогона: отказ помощника — ErrFindingInvalid с его словами, папка не по образцу — карты нет,
// остальное — как у загрузки.
func mergeErr(err error) error {
	switch {
	case errors.Is(err, project.ErrMergeRefused):
		return fmt.Errorf("%w: %s", exchange.ErrFindingInvalid, err.Error())
	case errors.Is(err, project.ErrInvalidMapFolder):
		return exchange.ErrMapNotFound
	}
	return mapProjectErr(err)
}

// findingKeys — ключи находок помощника слияния в типах exchange.
func findingKeys(keys []project.FindingKey) []exchange.FindingKey {
	out := make([]exchange.FindingKey, len(keys))
	for i, k := range keys {
		out[i] = exchange.FindingKey(k)
	}
	return out
}

// WithFindings — папки карт всех проектов, у которых файл находок лежал при последней загрузке или записи.
func (a *projectAdapter) WithFindings(ctx context.Context) ([]exchange.FolderKey, error) {
	folders, err := a.projects.FindingsMapFolders(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]exchange.FolderKey, len(folders))
	for i, f := range folders {
		out[i] = exchange.FolderKey{ProjectID: f.ProjectID, Slug: f.Slug}
	}
	return out, nil
}

// Behind — папки карт всех проектов, у которых файлы отстают от базы.
func (a *projectAdapter) Behind(ctx context.Context) ([]exchange.FolderKey, error) {
	folders, err := a.projects.BehindMapFolders(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]exchange.FolderKey, len(folders))
	for i, f := range folders {
		out[i] = exchange.FolderKey{ProjectID: f.ProjectID, Slug: f.Slug}
	}
	return out, nil
}

// mapWriteErr переводит ошибки записи в карту project.Trusted в ошибки exchange: нет папки — нет карты в базе.
// Files — файлы папки карты на диске с отпечатками по порядку файлов карты.
func (a *projectAdapter) Files(ctx context.Context, projectID, slug string) ([]exchange.DiskFile, error) {
	files, err := a.projects.ReadMap(ctx, projectID, slug)
	if err != nil {
		return nil, mapWriteErr(err)
	}
	prints := project.Fingerprints(files)
	out := make([]exchange.DiskFile, len(files))
	for i, f := range files {
		out[i] = exchange.DiskFile{File: exchange.File{Name: f.Name, Data: f.Data, Absent: f.Absent}, SHA256: prints[i].SHA256}
	}
	return out, nil
}

// Browse — папка карты и файлы её папки для показа со сверкой.
func (a *projectAdapter) Browse(ctx context.Context, projectID, slug string) (*exchange.FolderFiles, error) {
	browsed, err := a.projects.BrowseMapFolder(ctx, projectID, slug)
	if err != nil {
		return nil, mapWriteErr(err)
	}
	out := &exchange.FolderFiles{
		Folder: folderOf(browsed.Folder), Behind: browsed.Folder.Behind(), Root: browsed.Root,
		Files: make([]exchange.BrowseFile, len(browsed.Files)),
	}
	for i, f := range browsed.Files {
		out.Files[i] = exchange.BrowseFile{
			DiskFile: exchange.DiskFile{File: exchange.File{Name: f.Name, Data: f.Data, Absent: f.Absent}, SHA256: f.SHA256},
			ModTime:  f.ModTime, Unreadable: f.Unreadable, Tracked: f.Tracked, Changed: f.Changed,
		}
	}
	return out, nil
}

// OverwriteFiles — файлы карты из базы на место файлов папки в транзакции вызывающего: диск не тот, что в показе, —
// ErrPreviewStale.
func (a *projectAdapter) OverwriteFiles(
	ctx context.Context, projectID, slug string, files exchange.MapExport, seen []exchange.Fingerprint, at time.Time,
) error {
	prints := make([]project.Fingerprint, len(seen))
	for i, s := range seen {
		prints[i] = project.Fingerprint{Name: s.Name, SHA256: s.SHA256}
	}
	err := a.projects.OverwriteMapFiles(ctx, project.OverwriteMapFilesInput{
		WriteMapFilesInput: writeInput(projectID, slug, files, at), Seen: prints,
	})
	if errors.Is(err, project.ErrFilesChanged) {
		return exchange.ErrPreviewStale
	}
	return mapWriteErr(err)
}

func mapWriteErr(err error) error {
	switch {
	case errors.Is(err, project.ErrNotFound), errors.Is(err, project.ErrInvalidMapFolder):
		return exchange.ErrMapNotFound
	case errors.Is(err, project.ErrReadOnly):
		return exchange.ErrReadOnly
	case errors.Is(err, project.ErrFilesChanged):
		return exchange.ErrFilesDiverged
	case errors.Is(err, project.ErrStaleView):
		return exchange.ErrStaleView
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
		// Причина сбоя утилиты (код выхода и строка stderr с пределом длины) — текстом для лога, без sentinel'ов project.
		return fmt.Errorf("%w: %s", exchange.ErrLayerUtilityFailed, err.Error())
	case errors.Is(err, project.ErrUnreadableMapFile), errors.Is(err, project.ErrInvalidMapFolder):
		return exchange.ErrInvalidMapFiles
	case errors.Is(err, project.ErrConcurrentUpdate):
		return exchange.ErrFilesChanged
	case errors.Is(err, project.ErrProjectArchived):
		return exchange.ErrProjectArchived
	}
	return err
}

// mapsAdapter — порты exchange к домену xpm (MapRestorer, MapReader, MapEditor, MapPlanner).
type mapsAdapter struct {
	maps *xpm.Trusted
}

func newMapsAdapter(m *xpm.Trusted) *mapsAdapter { return &mapsAdapter{maps: m} }

func (a *mapsAdapter) PrepareMap(ctx context.Context, projectID, slug string, source []byte) (exchange.Save, error) {
	m, err := a.maps.PrepareMap(ctx, projectID, slug, source)
	if err != nil {
		return nil, mapXPMErr(err)
	}
	return func(ctx context.Context) error { return mapXPMErr(a.maps.SaveMap(ctx, m)) }, nil
}

// DeleteMap — карта уходит из базы в транзакции вызывающего.
func (a *mapsAdapter) DeleteMap(ctx context.Context, projectID, slug string) error {
	return mapXPMErr(a.maps.DeleteMap(ctx, projectID, slug))
}

// mapXPMErr переводит ошибки xpm.Trusted в ошибки exchange; nil и сбой инфраструктуры — как есть.
func mapXPMErr(err error) error {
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

// EditMap — правка карты в базе через xpm.Trusted: расчёт и проверки — сразу, запись карты — возвращённой Save.
func (a *mapsAdapter) EditMap(ctx context.Context, in exchange.MapEditInput) (*exchange.MapEdit, error) {
	edited, err := a.maps.EditMap(ctx, editInput(in))
	if err != nil {
		return nil, mapEditErr(err)
	}
	return &exchange.MapEdit{
		Pull: convert[exchange.ChangeItem](edited.Pull), Items: convert[exchange.ChangeItem](edited.Items), Source: edited.Map.Source,
		Save: func(ctx context.Context) error { return mapEditErr(a.maps.SaveMap(ctx, edited.Map)) },
	}, nil
}

// editInput — правка exchange в типах xpm.
func editInput(in exchange.MapEditInput) xpm.EditMapInput {
	return xpm.EditMapInput{
		ProjectID: in.ProjectID, Slug: in.Slug, Journal: convert[xpm.Item](in.Journal), Taken: in.Taken,
		View: convert[xpm.Item](in.View), Edit: xpm.Edit{
			Action: in.Action, Ref: in.Ref, Field: in.Field, Value: in.Value, Undo: convert[xpm.Item](in.Undo),
			Incoming: convert[xpm.Item](in.Incoming), Restore: convert[xpm.Item](in.Restore),
		},
	}
}

// PlanView — перенос и элементы правки на карте, какой её видел автор, через xpm.Trusted: карту в базе не меняет.
func (a *mapsAdapter) PlanView(ctx context.Context, in exchange.MapEditInput) (*exchange.MapEdit, error) {
	planned, err := a.maps.PlanView(ctx, editInput(in))
	if err != nil {
		return nil, mapEditErr(err)
	}
	return &exchange.MapEdit{Pull: convert[exchange.ChangeItem](planned.Pull), Items: convert[exchange.ChangeItem](planned.Items)}, nil
}

// Values — значения мест элементов на карте сейчас через xpm.Trusted.
func (a *mapsAdapter) Values(ctx context.Context, projectID, slug string, items []exchange.ChangeItem) ([]json.RawMessage, error) {
	values, err := a.maps.Values(ctx, projectID, slug, convert[xpm.Item](items))
	if err != nil {
		return nil, mapEditErr(err)
	}
	return values, nil
}

// mapEditErr переводит ошибки правки xpm.Trusted в ошибки exchange; почему карта не по схеме или кто ссылается —
// текстом для лога. nil и сбой инфраструктуры — как есть.
func mapEditErr(err error) error {
	switch {
	case errors.Is(err, xpm.ErrNotFound):
		return exchange.ErrMapNotFound
	case errors.Is(err, xpm.ErrInvalidMap):
		return fmt.Errorf("%w: %s", exchange.ErrInvalidResult, err.Error())
	case errors.Is(err, xpm.ErrBrokenReference):
		return fmt.Errorf("%w: %s", exchange.ErrBrokenReference, err.Error())
	case errors.Is(err, xpm.ErrFormatVersionMismatch):
		return exchange.ErrFormatVersionMismatch
	case errors.Is(err, xpm.ErrInvalidEdit):
		return exchange.ErrInvalidEdit
	case errors.Is(err, xpm.ErrElementNotFound):
		return exchange.ErrElementNotFound
	case errors.Is(err, xpm.ErrIDTaken):
		return exchange.ErrIDTaken
	case errors.Is(err, xpm.ErrNothingChanged):
		return exchange.ErrNothingChanged
	case errors.Is(err, xpm.ErrMapStable):
		return exchange.ErrMapStable
	case errors.Is(err, xpm.ErrLinkExists):
		return exchange.ErrLinkExists
	case errors.Is(err, xpm.ErrElementChanged):
		return exchange.ErrElementChanged
	}
	return err
}

// item — элемент правки в типах доменов: поля одни и те же.
type item interface {
	exchange.ChangeItem | xpm.Item | journal.Item
}

// convert — элементы правки в типах другого домена.
func convert[To, From item](items []From) []To {
	out := make([]To, len(items))
	for i, it := range items {
		out[i] = To(it)
	}
	return out
}

// NewMap — новая карта через xpm.Trusted: адрес, первая правка журнала и файл карты — сразу, запись карты — возвращённой
// Save. Почему карта не по схеме — текстом для лога.
func (a *mapsAdapter) NewMap(ctx context.Context, projectID string, taken []string, in exchange.CreateMapInput) (*exchange.CreatedMap, error) {
	created, err := a.maps.NewMap(ctx, projectID, taken, xpm.NewMapInput{
		Name: in.Name, Modality: in.Modality, Actor: in.Actor, Purpose: in.Purpose, Start: in.Start, End: in.End,
		Context: in.Context, Pair: in.Pair,
	})
	if errors.Is(err, xpm.ErrInvalidMap) {
		return nil, fmt.Errorf("%w: %s", exchange.ErrInvalidMap, err.Error())
	}
	if err != nil {
		return nil, err
	}
	return &exchange.CreatedMap{
		Slug: created.Slug, Items: convert[exchange.ChangeItem](created.Items), Source: created.Map.Source,
		Save: func(ctx context.Context) error { return mapXPMErr(a.maps.SaveMap(ctx, created.Map)) },
	}, nil
}

// LoadDiff — перенос и потери загрузки файла карты через xpm.Trusted.
func (a *mapsAdapter) LoadDiff(ctx context.Context, slug string, base, source []byte, journal []exchange.ChangeItem) (*exchange.LoadDiff, error) {
	d, err := a.maps.LoadDiff(ctx, slug, base, source, convert[xpm.Item](journal))
	if err != nil {
		return nil, mapXPMErr(err)
	}
	return &exchange.LoadDiff{Transfer: convert[exchange.ChangeItem](d.Transfer), Losses: convert[exchange.ChangeItem](d.Losses)}, nil
}

func (a *mapsAdapter) Map(ctx context.Context, projectID, slug string) (*exchange.Map, error) {
	m, err := a.maps.Map(ctx, projectID, slug)
	if errors.Is(err, xpm.ErrNotFound) {
		return nil, exchange.ErrMapNotFound
	}
	if err != nil {
		return nil, err
	}
	return &exchange.Map{Name: m.Name, Status: m.Status, Source: m.Source, Tree: m.Tree, Order: exchange.Order{
		Stages: m.Order.Stages, Channels: m.Order.Channels, Nodes: m.Order.Nodes, Zones: m.Order.Zones, Corridors: m.Order.Corridors,
	}}, nil
}

// Fields — поля первого уровня элемента вида по схеме слоя.
func (a *mapsAdapter) Fields(kind string) []string { return a.maps.Fields(kind) }

// Refs — адреса элементов карты в базе: нет карты — ErrMapNotFound, карта не разбирается — ErrInvalidMapFiles.
func (a *mapsAdapter) Refs(ctx context.Context, projectID, slug string) ([]string, error) {
	refs, err := a.maps.Refs(ctx, projectID, slug)
	if errors.Is(err, xpm.ErrNotFound) {
		return nil, exchange.ErrMapNotFound
	}
	return refs, mapXPMErr(err)
}

func (a *mapsAdapter) Heads(ctx context.Context, projectID string, slugs []string) (map[string]exchange.MapHead, error) {
	maps, err := a.maps.Heads(ctx, projectID, slugs)
	if err != nil {
		return nil, mapXPMErr(err)
	}
	out := make(map[string]exchange.MapHead, len(maps))
	for _, m := range maps {
		out[m.Slug] = exchange.MapHead{Name: m.Name, Status: m.Status, Modality: m.Modality, Purpose: m.Purpose}
	}
	return out, nil
}

// journalsAdapter — порты exchange к домену journal (JournalRestorer, JournalReader, JournalWriter).
type journalsAdapter struct {
	journals *journal.Trusted
}

func newJournalsAdapter(j *journal.Trusted) *journalsAdapter { return &journalsAdapter{journals: j} }

func (a *journalsAdapter) PrepareJournal(ctx context.Context, projectID, slug string, source []byte) (exchange.Save, error) {
	j, err := a.journals.PrepareJournal(ctx, projectID, slug, source)
	if err != nil {
		return nil, mapJournalErr(err)
	}
	return func(ctx context.Context) error { return mapJournalErr(a.journals.SaveJournal(ctx, j)) }, nil
}

// DeleteJournal — журнал уходит из базы в транзакции вызывающего.
func (a *journalsAdapter) DeleteJournal(ctx context.Context, projectID, slug string) error {
	return mapJournalErr(a.journals.DeleteJournal(ctx, projectID, slug))
}

// mapJournalErr переводит ошибки journal.Trusted в ошибки exchange; nil и сбой инфраструктуры — как есть.
func mapJournalErr(err error) error {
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

// Changes — правки журнала карты в базе по порядку.
func (a *journalsAdapter) Changes(ctx context.Context, projectID, slug string) ([]exchange.Change, error) {
	j, err := a.journals.Journal(ctx, projectID, slug)
	if err != nil {
		return nil, mapWriterErr(err)
	}
	return changesOf(j.Changes), nil
}

// List — правки журнала карты страницей по отбору: нет журнала — нет карты в базе.
func (a *journalsAdapter) List(
	ctx context.Context, projectID, slug string, filter exchange.ChangeFilter, page paging.Page,
) (*exchange.MapChanges, error) {
	l, err := a.journals.ListChanges(ctx, projectID, slug, journal.Selection{
		States: filter.States, Ref: filter.Ref, Desc: filter.Desc, Page: page,
	})
	if errors.Is(err, journal.ErrNotFound) {
		return nil, exchange.ErrMapNotFound
	}
	if err != nil {
		return nil, mapJournalErr(err)
	}
	out := &exchange.MapChanges{Version: l.Version, Counts: exchange.ChangeCounts{
		Pending: l.Counts.Pending(), Assumed: l.Counts.Assumed, Collisions: l.Counts.Collisions,
		Confirmed: l.Counts.Confirmed, Rejected: l.Counts.Rejected, Matched: l.Matched,
	}, Changes: make([]exchange.ListedChange, len(l.Changes))}
	for i, e := range l.Changes {
		out.Changes[i] = exchange.ListedChange{
			N: e.N, At: e.At, By: e.By, Action: e.Action, State: e.State, Items: convert[exchange.ChangeItem](e.Items),
			Decides: e.Decides,
		}
		if e.Decided != nil {
			out.Changes[i].Decided = &exchange.ChangeDecision{N: e.Decided.N, By: e.Decided.By, At: e.Decided.At, From: e.From}
		}
	}
	return out, nil
}

// FileJournal — журнал из файла правок карты: правки по порядку, элементы действующих и неразобранных правок; файл не
// разобрать — ErrInvalidMapFiles.
func (a *journalsAdapter) FileJournal(ctx context.Context, projectID, slug string, source []byte) (*exchange.FileJournal, error) {
	j, err := a.journals.PrepareJournal(ctx, projectID, slug, source)
	if err != nil {
		return nil, mapJournalErr(err)
	}
	out := &exchange.FileJournal{Changes: changesOf(j.Changes), Items: convert[exchange.ChangeItem](j.Effective()), Pending: []exchange.ChangeItem{}}
	for _, pending := range j.Pending() {
		out.Pending = append(out.Pending, convert[exchange.ChangeItem](pending.Items)...)
	}
	return out, nil
}

func changesOf(cs []journal.Change) []exchange.Change {
	out := make([]exchange.Change, len(cs))
	for i, c := range cs {
		out[i] = exchange.Change{N: c.N, At: c.At, By: c.By, Action: c.Action, State: c.State, Refs: c.Refs}
	}
	return out
}

// Replay — журнал карты для правки: элементы действующих правок, адреса всех элементов журнала, последняя правка by и
// карта, какой её видел автор на версии at.
func (a *journalsAdapter) Replay(ctx context.Context, projectID, slug, by string, at int) (*exchange.Replay, error) {
	r, err := a.journals.Replay(ctx, projectID, slug, by, at)
	if err != nil {
		return nil, mapWriterErr(err)
	}
	out := &exchange.Replay{Items: convert[exchange.ChangeItem](r.Items), Refs: r.Refs, Version: r.Version}
	if r.View != nil {
		out.View = convert[exchange.ChangeItem](r.View)
	}
	if r.Own != nil {
		out.Own = &exchange.OwnChange{
			N: r.Own.N, Action: r.Own.Action, Items: convert[exchange.ChangeItem](r.Own.Items),
			Restore: convert[exchange.ChangeItem](r.Restore),
		}
	}
	return out, nil
}

// File — файл правок журнала карты: в транзакции вызывающего — с её правками.
func (a *journalsAdapter) File(ctx context.Context, projectID, slug string) ([]byte, error) {
	j, err := a.journals.Journal(ctx, projectID, slug)
	if err != nil {
		return nil, mapWriterErr(err)
	}
	return j.Source, nil
}

// Recorded — правка по ключу запроса; нет журнала или правки по ключу — nil: запрос не записан.
func (a *journalsAdapter) Recorded(ctx context.Context, projectID, slug, requestID, hash string) (*exchange.EditMapOutput, error) {
	rec, err := a.journals.Recorded(ctx, projectID, slug, requestID, hash)
	if errors.Is(err, journal.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, mapWriterErr(err)
	}
	return recorded(rec), nil
}

// Created — адрес карты, которую завёл запрос проекта по ключу; запроса не было — пусто.
func (a *journalsAdapter) Created(ctx context.Context, projectID, requestID, hash string) (string, error) {
	slug, err := a.journals.Created(ctx, projectID, requestID, hash)
	return slug, mapWriterErr(err)
}

// Record — правки в журнал карты в транзакции вызывающего: ответ — последняя из них, правка запроса.
func (a *journalsAdapter) Record(ctx context.Context, in exchange.RecordInput) (*exchange.EditMapOutput, error) {
	rec, err := a.journals.Record(ctx, journal.RecordInput{
		ProjectID: in.ProjectID, Slug: in.Slug, Expected: in.Expected, RequestID: in.RequestID, Hash: in.Hash,
		Drafts: drafts(in.Drafts),
	})
	if err != nil {
		return nil, mapWriterErr(err)
	}
	return recorded(rec), nil
}

// Collides — правка, посчитанная на версии expected, столкнётся с правкой после неё (journal.Trusted).
func (a *journalsAdapter) Collides(ctx context.Context, projectID, slug string, expected int, items []exchange.ChangeItem) (bool, error) {
	collides, err := a.journals.Collides(ctx, projectID, slug, expected, convert[journal.Item](items))
	if err != nil {
		return false, mapWriterErr(err)
	}
	return collides, nil
}

// Decide — разбор столкновения в журнал карты в транзакции вызывающего: ответ — правка разбора.
func (a *journalsAdapter) Decide(ctx context.Context, in exchange.DecideInput) (*exchange.EditMapOutput, error) {
	rec, err := a.journals.Decide(ctx, journal.DecideInput{
		ProjectID: in.ProjectID, Slug: in.Slug, N: in.N, RequestID: in.RequestID, Hash: in.Hash, Drafts: drafts(in.Drafts),
	})
	if err != nil {
		return nil, mapWriterErr(err)
	}
	return recorded(rec), nil
}

// drafts — правки к записи в типах journal.
func drafts(in []exchange.Draft) []journal.Draft {
	out := make([]journal.Draft, len(in))
	for i, d := range in {
		out[i] = journal.Draft{At: d.At, By: d.By, Action: d.Action, Items: convert[journal.Item](d.Items)}
	}
	return out
}

// recorded — правка запроса — последняя из записанных — и версия журнала.
func recorded(rec *journal.Recorded) *exchange.EditMapOutput {
	last := rec.Changes[len(rec.Changes)-1]
	return &exchange.EditMapOutput{
		N: last.N, By: last.By, At: last.At, State: last.State, Items: placedItems(last.Items, nil), Version: rec.Version,
		Replayed: rec.Replayed,
	}
}

// placedItems — элементы правки journal в типах exchange с действующей правкой места: behind(элемент), nil — без неё.
func placedItems(items []journal.Item, behind func(journal.Item) *journal.Change) []exchange.PlacedItem {
	out := make([]exchange.PlacedItem, len(items))
	for i, it := range items {
		out[i] = exchange.PlacedItem{ChangeItem: exchange.ChangeItem(it)}
		if behind == nil {
			continue
		}
		if c := behind(it); c != nil {
			out[i].Behind = &exchange.ChangeStamp{N: c.N, By: c.By, At: c.At}
		}
	}
	return out
}

// mapWriterErr переводит ошибки записи journal.Trusted в ошибки exchange: нет журнала — нет карты в базе.
func mapWriterErr(err error) error {
	switch {
	case errors.Is(err, journal.ErrNotFound):
		return exchange.ErrMapNotFound
	case errors.Is(err, journal.ErrVersionAhead):
		return exchange.ErrVersionAhead
	case errors.Is(err, journal.ErrChangeNotFound):
		return exchange.ErrChangeNotFound
	case errors.Is(err, journal.ErrAlreadyDecided):
		return exchange.ErrChangeDecided
	case errors.Is(err, journal.ErrNotPending):
		return exchange.ErrChangeNotPending
	case errors.Is(err, journal.ErrLocked):
		return exchange.ErrElementLocked
	case errors.Is(err, journal.ErrInvalidChange):
		return exchange.ErrInvalidEdit
	case errors.Is(err, journal.ErrRequestReused):
		return exchange.ErrRequestReused
	}
	return mapJournalErr(err)
}

func (a *journalsAdapter) Journal(ctx context.Context, projectID, slug string) (*exchange.Journal, error) {
	j, err := a.journals.Journal(ctx, projectID, slug)
	if err != nil {
		return nil, mapWriterErr(err)
	}
	out := &exchange.Journal{Version: j.Version(), Pending: []exchange.Change{}, Locked: j.Locked()}
	for _, c := range j.Pending() {
		out.Pending = append(out.Pending, exchange.Change{
			N: c.N, At: c.At, By: c.By, Action: c.Action, State: c.State, Refs: c.Refs,
			Items: placedItems(c.Items, j.Behind),
		})
	}
	return out, nil
}

// Placed — элементы с действующей правкой места по журналу карты в базе (journal.Journal.Behind).
func (a *journalsAdapter) Placed(ctx context.Context, projectID, slug string, items []exchange.ChangeItem) ([]exchange.PlacedItem, error) {
	j, err := a.journals.Journal(ctx, projectID, slug)
	if err != nil {
		return nil, mapWriterErr(err)
	}
	return placedItems(convert[journal.Item](items), j.Behind), nil
}

func (a *journalsAdapter) Heads(ctx context.Context, projectID string, slugs []string) (map[string]exchange.JournalHead, error) {
	heads, err := a.journals.Heads(ctx, projectID, slugs)
	if err != nil {
		return nil, mapJournalErr(err)
	}
	out := make(map[string]exchange.JournalHead, len(heads))
	for slug, h := range heads {
		out[slug] = exchange.JournalHead{Version: h.Version, At: h.At, By: h.By, Pending: h.Pending}
	}
	return out, nil
}

// usersAdapter — порт exchange к домену user (Signatures).
type usersAdapter struct {
	users *user.Trusted
}

func newUsersAdapter(u *user.Trusted) *usersAdapter { return &usersAdapter{users: u} }

// Name — подпись правки: имя учётной записи; учётной записи нет — ErrNoSignature.
func (a *usersAdapter) Name(ctx context.Context, userID string) (string, error) {
	u, err := a.users.LookupByID(ctx, userID)
	if errors.Is(err, user.ErrNotFound) {
		return "", exchange.ErrNoSignature
	}
	if err != nil {
		return "", err
	}
	return u.Name, nil
}
