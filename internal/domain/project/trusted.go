package project

import (
	"context"
	"errors"
	"slices"
	"time"

	"go.uber.org/fx"

	"git.stit.tech/stit-core/golibinfra/pgkit"
)

type TrustedDeps struct {
	fx.In

	Projects ProjectRepository
	Folders  MapFolderRepository
	Fork     StrategyFork
	Builtin  BuiltinMaps
	Tx       pgkit.Transactor
}

// Trusted — операции project для обмена с файлами и доменов карт, без policy: решение принял вызывающий, и берут их
// только адаптеры module/ потребителей (archtest).
type Trusted struct {
	d TrustedDeps
}

// TrustedErrors — ошибки каждого метода Trusted, кроме сбоев инфраструктуры: адаптер потребителя переводит ошибки
// методов, которые зовёт; перечень держат тест Trusted и archtest.
var TrustedErrors = map[string][]error{
	"ListMaps":            {ErrNotFound, ErrStrategyUnavailable, ErrOutsideProjects, ErrStrategyNotFound, ErrUnreadableMapFile},
	"ReadMap":             {ErrNotFound, ErrInvalidMapFolder, ErrStrategyUnavailable, ErrOutsideProjects, ErrStrategyNotFound, ErrUnreadableMapFile},
	"RecordMapFolderSync": {ErrNotFound, ErrInvalidMapFolder, ErrConcurrentUpdate, ErrProjectArchived},
	"CheckMap": {
		ErrNotFound, ErrInvalidMapFolder, ErrStrategyUnavailable, ErrOutsideProjects, ErrStrategyNotFound, ErrUnreadableMapFile,
		ErrFormatVersionMismatch, ErrLayerCheckFailed, ErrLayerUtilityFailed,
	},
	"CheckMapEdit": {
		ErrNotFound, ErrInvalidMapFolder, ErrStrategyUnavailable, ErrOutsideProjects, ErrStrategyNotFound, ErrUnreadableMapFile,
		ErrFormatVersionMismatch, ErrLayerCheckFailed, ErrLayerUtilityFailed,
	},
	"CheckRules": {ErrNotFound, ErrStrategyUnavailable, ErrLayerUtilityFailed},
	"MergeMapFindings": {
		ErrNotFound, ErrInvalidMapFolder, ErrStrategyUnavailable, ErrOutsideProjects, ErrStrategyNotFound, ErrUnreadableMapFile,
		ErrFormatVersionMismatch, ErrLayerUtilityFailed, ErrMergeRefused,
	},
	"ListMapFolders":  {ErrNotFound},
	"BrowseMapFolder": {ErrNotFound, ErrStrategyUnavailable, ErrOutsideProjects, ErrStrategyNotFound},
	"BeginMapWrite": {
		ErrNotFound, ErrInvalidMapFolder, ErrStrategyUnavailable, ErrOutsideProjects, ErrStrategyNotFound, ErrUnreadableMapFile,
		ErrProjectArchived, ErrReadOnly, ErrFilesChanged, ErrStaleView,
	},
	"BeginMapFilesWrite": {ErrNotFound, ErrInvalidMapFolder},
	"WriteMapFiles": {
		ErrNotFound, ErrInvalidMapFolder, ErrStrategyUnavailable, ErrOutsideProjects, ErrStrategyNotFound, ErrUnreadableMapFile,
		ErrFormatVersionMismatch, ErrLayerUtilityFailed,
	},
	"BehindMapFolders":   {},
	"FindingsMapFolders": {},
	"OverwriteMapFiles": {
		ErrNotFound, ErrInvalidMapFolder, ErrReadOnly, ErrFilesChanged, ErrStrategyUnavailable, ErrOutsideProjects,
		ErrStrategyNotFound, ErrUnreadableMapFile, ErrFormatVersionMismatch, ErrLayerUtilityFailed, ErrProjectArchived,
	},
	"EnsureBuiltinProjects": {
		ErrBuiltInProject, ErrInvalidOrg, ErrInvalidName, ErrInvalidStrategy, ErrStrategyUnavailable, ErrOutsideProjects,
		ErrStrategyNotFound, ErrUnreadableMapFile, ErrFilesChanged, ErrConcurrentUpdate, ErrStrategyTaken,
	},
	"RecordBuiltinMapFolder": {ErrNotFound, ErrInvalidMapFolder, ErrConcurrentUpdate},
	"CreateMapFolder":        {ErrNotFound, ErrInvalidMapFolder, ErrConcurrentUpdate, ErrProjectArchived},
	"DefaultMap":             {},
	"StaleBuiltinMaps":       {ErrNotFound},
	"BeginRetireBuiltinMap":  {ErrNotFound},
	"RetireBuiltinMap": {
		ErrNotFound, ErrStrategyUnavailable, ErrOutsideProjects, ErrStrategyNotFound, ErrUnreadableMapFile, ErrFilesChanged,
	},
}

func NewTrusted(d TrustedDeps) *Trusted { return &Trusted{d: d} }

// ListMaps — slug карт форка проекта по алфавиту.
func (t *Trusted) ListMaps(ctx context.Context, projectID string) ([]string, error) {
	p, err := t.d.Projects.GetByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return t.d.Fork.Maps(ctx, p.Strategy)
}

// ReadMap — файлы карты slug форка проекта по порядку MapFiles: содержимое или его нет; отпечатки — Fingerprints.
func (t *Trusted) ReadMap(ctx context.Context, projectID, slug string) ([]MapFile, error) {
	if !slugPattern.MatchString(slug) {
		return nil, ErrInvalidMapFolder
	}
	p, err := t.d.Projects.GetByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return t.d.Fork.ReadMap(ctx, p.Strategy, slug)
}

// BrowseMapFolder — папка карты slug проекта и её файлы для показа: содержимое, время изменения и сверка с отпечатками
// папки; состояние папки — по этой сверке, в базу оно не пишется. Нет проекта или папки — ErrNotFound.
func (t *Trusted) BrowseMapFolder(ctx context.Context, projectID, slug string) (*BrowsedFolder, error) {
	owner, err := t.d.Projects.GetByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	folders, err := t.d.Folders.List(ctx, projectID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(folders, func(f *MapFolder) bool { return f.Slug == slug })
	if i < 0 {
		return nil, ErrNotFound
	}
	files, err := t.d.Fork.ReadFolder(ctx, owner.Strategy, slug)
	if err != nil {
		return nil, err
	}
	folders[i].FilesWrite = t.d.Fork.WriteAccess(ctx, owner.Strategy, slug)
	return &BrowsedFolder{Folder: folders[i], Root: owner.Root(), Files: folders[i].Browse(files)}, nil
}

// CheckMap — карта slug форка проекта проверена утилитой слоя после сверки формата схем форка: находки; ошибки среди
// них — ещё и ErrLayerCheckFailed.
func (t *Trusted) CheckMap(ctx context.Context, projectID, slug string) ([]Finding, []MapFile, error) {
	if !slugPattern.MatchString(slug) {
		return nil, nil, ErrInvalidMapFolder
	}
	p, err := t.d.Projects.GetByID(ctx, projectID)
	if err != nil {
		return nil, nil, err
	}
	return t.d.Fork.Check(ctx, p.Strategy, slug)
}

// CheckRules — реестр правил утилиты слоя, которой читают форк проекта.
func (t *Trusted) CheckRules(ctx context.Context, projectID string) ([]Rule, error) {
	p, err := t.d.Projects.GetByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return t.d.Fork.Rules(ctx, p.Strategy)
}

// CheckMapEdit — карта slug проекта после правки проверена утилитой слоя на снимке форка, где файл карты — source, а
// файл правок — changes: находки; ошибки среди них — ещё и ErrLayerCheckFailed.
func (t *Trusted) CheckMapEdit(ctx context.Context, projectID, slug string, source, changes []byte) ([]Finding, error) {
	if !slugPattern.MatchString(slug) {
		return nil, ErrInvalidMapFolder
	}
	p, err := t.d.Projects.GetByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	layer := "docs/xpm/" + slug + "/"
	return t.d.Fork.CheckEdit(ctx, p.Strategy, slug, []MapFile{
		{Name: layer + "map.yaml", Data: source}, {Name: layer + "map.changes.yaml", Data: changes},
	})
}

// MergeMapFindings — прогон аудита run слит с находками карты slug проекта помощником общей проверки на снимке форка,
// где файл карты — source, а файл находок — findings из базы (nil — его нет): новый файл находок и ключи по спискам.
func (t *Trusted) MergeMapFindings(ctx context.Context, projectID, slug string, source, findings, run []byte) (*MergedFindings, error) {
	if !slugPattern.MatchString(slug) {
		return nil, ErrInvalidMapFolder
	}
	p, err := t.d.Projects.GetByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	return t.d.Fork.MergeFindings(ctx, p.Strategy, slug, source, findings, run)
}

// ListMapFolders — папки карт проекта в базе: доступ, отпечатки, отметка загрузки, состояние и пишет ли приложение файлы
// папки на этом устройстве; порядок — по адресу карты, у встроенного проекта — по описи, карты вне описи — за ними.
func (t *Trusted) ListMapFolders(ctx context.Context, projectID string) ([]*MapFolder, error) {
	p, err := t.d.Projects.GetByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	folders, err := t.d.Folders.List(ctx, projectID)
	if err != nil {
		return nil, err
	}
	for _, f := range folders {
		f.FilesWrite = t.d.Fork.WriteAccess(ctx, p.Strategy, f.Slug)
	}
	if p.Origin != OriginBuiltin {
		return folders, nil
	}
	bp, _ := t.d.Builtin.Catalog().project(p.Org)
	return bp.order(folders), nil
}

// RecordMapFolderSync отмечает, что обмен с файлами сделал с папкой карты: завёл её при первой загрузке или загрузил
// файлы. Папка — под замком строки до конца транзакции вызывающего; проект в архиве — ErrProjectArchived.
func (t *Trusted) RecordMapFolderSync(ctx context.Context, in RecordMapFolderSyncInput) (*MapFolder, error) {
	var folder *MapFolder
	err := t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		p, err := t.d.Projects.GetByID(txCtx, in.ProjectID)
		if err != nil {
			return err
		}
		if !p.CanWrite() {
			return ErrProjectArchived
		}
		folder, err = syncFolder(txCtx, t.d.Folders, in)
		return err
	})
	if err != nil {
		return nil, err
	}
	return folder, nil
}

// syncFolder — папка карты по исходу обмена: новая заводится, у загруженной — отпечатки и отметка загрузки.
func syncFolder(ctx context.Context, folders MapFolderRepository, in RecordMapFolderSyncInput) (*MapFolder, error) {
	switch in.Outcome {
	case OutcomeNew:
		f, err := NewMapFolder(in.ProjectID, in.Slug, in.Access, in.Reason)
		if err != nil {
			return nil, err
		}
		return f, folders.Insert(ctx, f)
	case OutcomeLoaded:
		f, err := folders.GetForUpdate(ctx, in.ProjectID, in.Slug)
		if err != nil {
			return nil, err
		}
		if err := f.RecordLoaded(in.Files, in.Stamp); err != nil {
			return nil, err
		}
		return f, folders.Update(ctx, f)
	}
	return nil, ErrInvalidMapFolder
}

// CreateMapFolder заводит папку новой карты slug проекта в транзакции вызывающего: карта правится, файлы отстают от
// базы — их пишет запись после транзакции. Проект в архиве — ErrProjectArchived, папка с этим адресом уже есть —
// ErrConcurrentUpdate.
func (t *Trusted) CreateMapFolder(ctx context.Context, projectID, slug string) (*MapFolder, error) {
	p, err := t.d.Projects.GetByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if !p.CanWrite() {
		return nil, ErrProjectArchived
	}
	f, err := NewMapFolder(projectID, slug, AccessEditable, "")
	if err != nil {
		return nil, err
	}
	if err := t.d.Folders.Insert(ctx, f); err != nil {
		return nil, err
	}
	f.NoteWrite()
	return f, t.d.Folders.Update(ctx, f)
}

// BeginMapWrite открывает запись в карту in.Slug проекта с вида, открытого после загрузки seen (nil — загрузки не
// было), в транзакции вызывающего: папка — под замком строки до её конца, файлы карты на диске сверены под этим замком
// с записанными и с выгрузкой базы in: файл, совпавший с выгрузкой, записало приложение, и папка его запоминает.
// Проверки GateWrite пройдены, счётчик записей вырос. Папка — с отметкой загрузки: из неё подпись и время отложенного
// переноса.
func (t *Trusted) BeginMapWrite(ctx context.Context, in WriteMapFilesInput, seen *time.Time) (*MapFolder, error) {
	projectID, slug := in.ProjectID, in.Slug
	if !slugPattern.MatchString(slug) {
		return nil, ErrInvalidMapFolder
	}
	var folder *MapFolder
	err := t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		f, err := t.d.Folders.GetForUpdate(txCtx, projectID, slug)
		if err != nil {
			return err
		}
		p, err := t.d.Projects.GetByID(txCtx, projectID)
		if err != nil {
			return err
		}
		files, err := t.d.Fork.ReadMap(txCtx, p.Strategy, slug)
		if err != nil {
			return err
		}
		disk, own := Fingerprints(files), Fingerprints(writeSet(in))
		f.NoteDisk(f.CompareWrite(disk, own))
		if err := f.GateWrite(p.CanWrite(), seen); err != nil {
			return err
		}
		f.AdoptWritten(disk, own)
		f.NoteWrite()
		folder = f
		return t.d.Folders.Update(txCtx, f)
	})
	if err != nil {
		return nil, err
	}
	return folder, nil
}

// BeginMapFilesWrite — папка карты slug проекта под замком строки до конца транзакции вызывающего: true — файлы отстают
// от базы, пора писать.
func (t *Trusted) BeginMapFilesWrite(ctx context.Context, projectID, slug string) (bool, error) {
	if !slugPattern.MatchString(slug) {
		return false, ErrInvalidMapFolder
	}
	var behind bool
	err := t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		f, err := t.d.Folders.GetForUpdate(txCtx, projectID, slug)
		if err != nil {
			return err
		}
		behind = f.Behind()
		return nil
	})
	return behind, err
}

// staleTempAge — с какого возраста временный файл записи — остаток оборванной записи: запись держит его доли секунды.
const staleTempAge = time.Hour

// WriteMapFilesInput — файлы карты slug проекта из базы: файл слоя Source, файл правок Changes и файл комментариев
// Comments (nil — такого файла нет), файл находок Findings (nil — записей нет, файла быть не должно); At — время записи.
type WriteMapFilesInput struct {
	ProjectID string
	Slug      string
	Source    []byte
	Changes   []byte
	Comments  []byte
	Findings  []byte
	At        time.Time
}

// WriteMapFiles пишет файлы карты из базы в папку проекта в транзакции вызывающего, под замком папки: файл слоя, файл
// правок и map.md, который собирает утилита слоя. Диск сверяется до записи и ещё раз прямо перед заменой файлов: файлы,
// изменённые или пропавшие мимо приложения, не трогаются, у папки — их состояние, ответ — false. Остатки оборванной
// записи этих файлов старше staleTempAge убираются; запись — временный файл и переименование в той же папке; у папки —
// отпечатки записанного и время записи, файлы догнали базу.
func (t *Trusted) WriteMapFiles(ctx context.Context, in WriteMapFilesInput) (bool, error) {
	if !slugPattern.MatchString(in.Slug) {
		return false, ErrInvalidMapFolder
	}
	var written bool
	err := t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		f, err := t.d.Folders.GetForUpdate(txCtx, in.ProjectID, in.Slug)
		if err != nil {
			return err
		}
		p, err := t.d.Projects.GetByID(txCtx, in.ProjectID)
		if err != nil {
			return err
		}
		// map.md — до чтения диска: сборка идёт секунды, и файл, сохранённый мимо приложения за это время, сверка увидит.
		md, err := t.d.Fork.Build(txCtx, p.Strategy, in.Slug, in.Source)
		if err != nil {
			return err
		}
		files, err := t.d.Fork.ReadMap(txCtx, p.Strategy, in.Slug)
		if err != nil {
			return err
		}
		next, disk := writeSet(in), Fingerprints(files)
		if c := f.CompareWrite(disk, Fingerprints(next)); c.Missing || len(c.Changed) > 0 {
			f.NoteDisk(c)
			return t.d.Folders.Update(txCtx, f)
		}
		switch err := writeMapFiles(txCtx, t.d, f, p.Strategy, in, disk, md); {
		case errors.Is(err, ErrFilesChanged):
			return noteChanged(txCtx, t.d, f, p.Strategy, in)
		case err != nil:
			return err
		}
		written = true
		return nil
	})
	return written && err == nil, err
}

// OverwriteMapFilesInput — файлы карты из базы на место файлов папки, которые человек видел в показе: Seen — их
// отпечатки по порядку MapFiles.
type OverwriteMapFilesInput struct {
	WriteMapFilesInput
	Seen []Fingerprint
}

// OverwriteMapFiles заменяет файлы карты slug проекта файлами из базы в транзакции вызывающего, под замком папки, —
// и те, что изменены или пропали мимо приложения; остальные файлы папки принимаются как есть. Карта только для
// чтения — ErrReadOnly, проект в архиве — ErrProjectArchived; диск не тот, что в показе, — ErrFilesChanged.
func (t *Trusted) OverwriteMapFiles(ctx context.Context, in OverwriteMapFilesInput) error {
	if !slugPattern.MatchString(in.Slug) {
		return ErrInvalidMapFolder
	}
	return t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		f, err := t.d.Folders.GetForUpdate(txCtx, in.ProjectID, in.Slug)
		if err != nil {
			return err
		}
		if f.Access != AccessEditable {
			return ErrReadOnly
		}
		p, err := t.d.Projects.GetByID(txCtx, in.ProjectID)
		if err != nil {
			return err
		}
		if !p.CanWrite() {
			return ErrProjectArchived
		}
		md, err := t.d.Fork.Build(txCtx, p.Strategy, in.Slug, in.Source)
		if err != nil {
			return err
		}
		files, err := t.d.Fork.ReadMap(txCtx, p.Strategy, in.Slug)
		if err != nil {
			return err
		}
		disk := Fingerprints(files)
		if !slices.Equal(disk, in.Seen) {
			return ErrFilesChanged
		}
		return writeMapFiles(txCtx, t.d, f, p.Strategy, in.WriteMapFilesInput, disk, md)
	})
}

// writeSet — файлы карты из базы, которые пишет приложение, по порядку MapFiles: файл слоя, файл комментариев и файл
// правок, если они есть, и файл находок — без записей его быть не должно (CTX-F03).
func writeSet(in WriteMapFilesInput) []MapFile {
	layer := "docs/xpm/" + in.Slug + "/"
	next := []MapFile{{Name: layer + "map.yaml", Data: in.Source}}
	if in.Comments != nil {
		next = append(next, MapFile{Name: layer + "map.comments.yaml", Data: in.Comments})
	}
	if in.Changes != nil {
		next = append(next, MapFile{Name: layer + "map.changes.yaml", Data: in.Changes})
	}
	return append(next, MapFile{Name: layer + "map.findings.yaml", Data: in.Findings, Absent: in.Findings == nil})
}

// writeMapFiles — файлы карты из базы и собранный map.md в папку проекта поверх диска disk, по которому сверили запись:
// остатки оборванной записи убраны; файл, изменённый после сверки, — ErrFilesChanged, ничего не переименовано; у
// папки — отпечатки записанного и время записи.
func writeMapFiles(
	ctx context.Context, d TrustedDeps, f *MapFolder, strategy string, in WriteMapFilesInput, disk []Fingerprint, md []byte,
) error {
	layer, next := "docs/xpm/"+in.Slug+"/", writeSet(in)
	temps := []string{layer + "map.yaml", layer + "map.comments.yaml", layer + "map.changes.yaml", layer + "map.findings.yaml", layer + "map.md"}
	if err := d.Fork.Sweep(ctx, strategy, temps, in.At.Add(-staleTempAge)); err != nil {
		return err
	}
	if err := d.Fork.Write(ctx, strategy, append(next, MapFile{Name: layer + "map.md", Data: md}), disk); err != nil {
		return err
	}
	f.RecordWritten(disk, Fingerprints(next), in.At)
	return d.Folders.Update(ctx, f)
}

// BehindMapFolders — папки карт всех проектов, у которых файлы отстают от базы, по проекту и адресу карты.
func (t *Trusted) BehindMapFolders(ctx context.Context) ([]*MapFolder, error) {
	return t.d.Folders.ListBehind(ctx)
}

// FindingsMapFolders — папки карт всех проектов, у которых файл находок лежал при последней загрузке или записи: у папки
// есть его отпечаток; по проекту и адресу карты.
func (t *Trusted) FindingsMapFolders(ctx context.Context) ([]*MapFolder, error) {
	folders, err := t.d.Folders.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(folders, func(f *MapFolder) bool { return !f.Holds("map.findings.yaml") }), nil
}

// noteChanged — у папки — состояние диска, когда запись остановил файл, сохранённый мимо приложения после сверки.
func noteChanged(ctx context.Context, d TrustedDeps, f *MapFolder, strategy string, in WriteMapFilesInput) error {
	files, err := d.Fork.ReadMap(ctx, strategy, in.Slug)
	if err != nil {
		return err
	}
	f.NoteDisk(f.CompareWrite(Fingerprints(files), Fingerprints(writeSet(in))))
	return d.Folders.Update(ctx, f)
}
