package project

import (
	"context"
	"time"

	"go.uber.org/fx"

	"git.stit.tech/stit-core/golibinfra/pgkit"
)

type TrustedDeps struct {
	fx.In

	Projects ProjectRepository
	Folders  MapFolderRepository
	Fork     StrategyFork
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
	"RecordMapFolderSync": {ErrNotFound, ErrInvalidMapFolder, ErrConcurrentUpdate},
	"CheckMap": {
		ErrNotFound, ErrInvalidMapFolder, ErrStrategyUnavailable, ErrOutsideProjects, ErrStrategyNotFound, ErrUnreadableMapFile,
		ErrFormatVersionMismatch, ErrLayerCheckFailed, ErrLayerUtilityFailed,
	},
	"CheckMapEdit": {
		ErrNotFound, ErrInvalidMapFolder, ErrStrategyUnavailable, ErrOutsideProjects, ErrStrategyNotFound, ErrUnreadableMapFile,
		ErrFormatVersionMismatch, ErrLayerCheckFailed, ErrLayerUtilityFailed,
	},
	"ListMapFolders": {ErrNotFound},
	"BeginMapWrite": {
		ErrNotFound, ErrInvalidMapFolder, ErrStrategyUnavailable, ErrOutsideProjects, ErrStrategyNotFound, ErrUnreadableMapFile,
		ErrReadOnly, ErrFilesChanged, ErrStaleView,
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

// ListMapFolders — папки карт проекта в базе по адресу карты: доступ, отпечатки, отметка загрузки и состояние.
func (t *Trusted) ListMapFolders(ctx context.Context, projectID string) ([]*MapFolder, error) {
	if _, err := t.d.Projects.GetByID(ctx, projectID); err != nil {
		return nil, err
	}
	return t.d.Folders.List(ctx, projectID)
}

// RecordMapFolderSync отмечает, что обмен с файлами сделал с папкой карты: завёл её при первой загрузке или загрузил
// файлы. Папка — под замком строки до конца транзакции вызывающего.
func (t *Trusted) RecordMapFolderSync(ctx context.Context, in RecordMapFolderSyncInput) (*MapFolder, error) {
	var folder *MapFolder
	err := t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		var err error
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

// BeginMapWrite открывает запись в карту slug проекта с вида, открытого после загрузки seen (nil — загрузки не было), в
// транзакции вызывающего: папка — под замком строки до её конца, файлы карты на диске сверены с записанными под этим
// замком, проверки GateWrite пройдены, счётчик записей вырос. Папка — с отметкой загрузки: из неё подпись и время
// отложенного переноса.
func (t *Trusted) BeginMapWrite(ctx context.Context, projectID, slug string, seen *time.Time) (*MapFolder, error) {
	if !slugPattern.MatchString(slug) {
		return nil, ErrInvalidMapFolder
	}
	var folder *MapFolder
	err := t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		f, err := t.d.Folders.GetForUpdate(txCtx, projectID, slug)
		if err != nil {
			return err
		}
		files, err := t.ReadMap(txCtx, projectID, slug)
		if err != nil {
			return err
		}
		f.NoteDisk(f.Compare(Fingerprints(files)))
		if err := f.GateWrite(seen); err != nil {
			return err
		}
		f.NoteWrite()
		folder = f
		return t.d.Folders.Update(txCtx, f)
	})
	if err != nil {
		return nil, err
	}
	return folder, nil
}
