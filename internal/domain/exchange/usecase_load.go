package exchange

import (
	"bytes"
	"context"
	"slices"

	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

// syncChanged — состояние папки: файлы карты изменились мимо приложения.
const syncChanged = "changed"

// LoadMapFolder — «загрузить из файлов» карту slug проекта, которая уже в базе, а её файлы изменились мимо приложения.
// Файлы проверяет утилита слоя, план считается под замком папки по тем же файлам: показ называет случай, потери,
// новые правки, перенос и остановку; подтверждение той же транзакцией кладёт журнал, карту и комментарии файлов поверх
// базы, а папке — их отпечатки и новую отметку загрузки с подписью человека или «агент». Подтверждают показ, который
// видели, иначе ErrLoadPreviewStale; загружают случаи load и load-or-overwrite без остановки, unchanged ничего не пишет.
// Перенос ляжет в журнал перед следующей правкой.
func (uc *Usecase) LoadMapFolder(ctx context.Context, in LoadMapFolderInput) (*LoadPlanReport, error) {
	caller, ok := identity.From(ctx)
	if !ok {
		return nil, &policy.ForbiddenError{Reason: "no identity"}
	}
	if d := uc.d.Policy.CanLoadProject(ctx, caller); !d.IsAllowed {
		return nil, &policy.ForbiddenError{Reason: d.Reason}
	}
	if in.Confirm && len(in.Seen) == 0 {
		return nil, ErrLoadPreviewStale
	}
	folders, err := uc.d.Folders.List(ctx, in.ProjectID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(folders, func(f Folder) bool { return f.Slug == in.Slug })
	if i < 0 {
		return nil, ErrMapNotFound
	}
	disk, err := uc.d.Folders.Files(ctx, in.ProjectID, in.Slug)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(disk, func(f DiskFile) bool { return f.Name == layerFile(in.Slug, "map.yaml") && !f.Absent }) {
		if in.Confirm {
			return nil, ErrLoadNotAllowed
		}
		return emptyPlan(PlanMissing, disk), nil
	}
	findings, files, err := uc.d.Strategy.Check(ctx, in.ProjectID, in.Slug)
	if err != nil {
		uc.d.Log.Warn(ctx, "layer check refused the map", "project_id", in.ProjectID, "map", in.Slug, "findings", len(findings),
			"error", err.Error())
		return nil, err
	}
	by := loader
	if in.Confirm && !caller.Agent {
		if by, err = uc.d.Signatures.Name(ctx, caller.UserID); err != nil {
			return nil, err
		}
	}
	var out *LoadPlanReport
	err = uc.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		var err error
		out, err = uc.loadFolder(txCtx, in, files, folders[i].Sync, by)
		return err
	})
	if err != nil {
		return nil, err
	}
	out.Findings = findings
	if out.Loaded != nil {
		uc.d.Log.Info(ctx, "map loaded from changed files", "project_id", in.ProjectID, "map", in.Slug, "case", out.Case,
			"new", len(out.New), "transfer", len(out.Transfer))
	}
	return out, nil
}

// loadFolder — план загрузки файлов files, которые проверила утилита, под замком папки и, у подтверждения, запись
// журнала, карты и папки. Диск под замком не тот, что проверен, — показ устарел. Журнал и карта файлов — те же, что
// в базе, а папка не отмечала изменений других её файлов (sync), — загружать нечего.
func (uc *Usecase) loadFolder(ctx context.Context, in LoadMapFolderInput, files []File, sync, by string) (*LoadPlanReport, error) {
	if _, err := uc.d.Folders.BeginFilesWrite(ctx, in.ProjectID, in.Slug); err != nil {
		return nil, err
	}
	disk, err := uc.d.Folders.Files(ctx, in.ProjectID, in.Slug)
	if err != nil {
		return nil, err
	}
	if !sameFiles(disk, files) {
		return nil, ErrLoadPreviewStale
	}
	export, err := uc.export(ctx, in.ProjectID, in.Slug)
	if err != nil {
		return nil, err
	}
	source, changes := export.Source, export.Changes
	own, err := uc.d.Journal.Changes(ctx, in.ProjectID, in.Slug)
	if err != nil {
		return nil, err
	}
	fileSource, fileChanges := data(files, layerFile(in.Slug, "map.yaml")), data(files, layerFile(in.Slug, "map.changes.yaml"))
	theirs, err := uc.d.Journal.FileJournal(ctx, in.ProjectID, in.Slug, fileChanges)
	if err != nil {
		return nil, err
	}
	diff, err := uc.d.Planner.LoadDiff(ctx, in.Slug, source, fileSource, theirs.Items)
	if err != nil {
		return nil, err
	}
	same := bytes.Equal(source, fileSource) && bytes.Equal(changes, fileChanges) && sync != syncChanged
	out := loadPlan(own, theirs.Changes, same)
	out.Files, out.Losses, out.Transfer, out.Stop = prints(disk), diff.Losses, diff.Transfer, loadStop(diff.Transfer, theirs.Pending)
	if !in.Confirm || out.Case == PlanUnchanged {
		return out, nil
	}
	if err := loadable(out, in.Seen); err != nil {
		return nil, err
	}
	saveJournal, err := uc.d.Journals.PrepareJournal(ctx, in.ProjectID, in.Slug, fileChanges)
	if err != nil {
		return nil, err
	}
	saveMap, err := uc.d.Maps.PrepareMap(ctx, in.ProjectID, in.Slug, fileSource)
	if err != nil {
		return nil, err
	}
	saveComments, err := uc.d.Comments.PrepareComments(ctx, in.ProjectID, in.Slug,
		data(files, layerFile(in.Slug, "map.comments.yaml")))
	if err != nil {
		return nil, err
	}
	saveFindings, err := uc.d.Findings.PrepareFindings(ctx, in.ProjectID, in.Slug, data(files, layerFile(in.Slug, "map.findings.yaml")))
	if err != nil {
		return nil, err
	}
	stamp := Stamp{By: by, At: uc.d.Clock.Now()}
	if err := saveJournal(ctx); err != nil {
		return nil, err
	}
	if err := saveMap(ctx); err != nil {
		return nil, err
	}
	if err := saveComments(ctx); err != nil {
		return nil, err
	}
	if err := saveFindings(ctx); err != nil {
		return nil, err
	}
	if err := uc.d.Folders.Reload(ctx, in.ProjectID, in.Slug, files, stamp); err != nil {
		return nil, err
	}
	out.Loaded = &stamp
	return out, nil
}

// emptyPlan — план случая c без расчёта: файлы диска disk и пустые списки.
func emptyPlan(c string, disk []DiskFile) *LoadPlanReport {
	return &LoadPlanReport{
		Case: c, Files: prints(disk), Losses: []ChangeItem{}, New: []int{}, ChangedInside: []int{}, Transfer: []ChangeItem{},
		Findings: []Finding{},
	}
}

// prints — отпечатки файлов диска по порядку.
func prints(disk []DiskFile) []Fingerprint {
	out := make([]Fingerprint, len(disk))
	for i, f := range disk {
		out[i] = Fingerprint{Name: f.Name, SHA256: f.SHA256}
	}
	return out
}

// sameFiles — на диске disk те же файлы, что files: имена по порядку и содержимое.
func sameFiles(disk []DiskFile, files []File) bool {
	return slices.EqualFunc(disk, files, func(d DiskFile, f File) bool {
		return d.Name == f.Name && d.Absent == f.Absent && bytes.Equal(d.Data, f.Data)
	})
}
