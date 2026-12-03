package exchange

import (
	"bytes"
	"context"
	"slices"

	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

// OverwriteMapFiles — «перезаписать файлы»: файлы карты slug проекта изменили мимо приложения или их нет, а человек
// решил оставить базу. Показ называет, что станет с каждым файлом папки и чьё содержимое пропадёт; подтверждение
// пишет файлы базы тем же путём, что после правки, если диск тот, что видели в показе, иначе ErrPreviewStale. Правки
// файла правок, которых нет в журнале базы, перезапись стёрла бы — ErrOverwriteNotAllowed. Журнала перезапись не
// пишет.
func (uc *Usecase) OverwriteMapFiles(ctx context.Context, in OverwriteMapFilesInput) (*OverwriteReport, error) {
	caller, ok := identity.From(ctx)
	if !ok {
		return nil, &policy.ForbiddenError{Reason: "no identity"}
	}
	if d := uc.d.Policy.CanOverwriteMap(ctx, caller); !d.IsAllowed {
		return nil, &policy.ForbiddenError{Reason: d.Reason}
	}
	if in.Confirm && len(in.Seen) == 0 {
		return nil, ErrPreviewStale
	}
	var out *OverwriteReport
	err := uc.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		// Замок папки — до чтения базы: правка, которая придёт следом, ждёт его, и в файлы не уйдёт карта без неё.
		if _, err := uc.d.Folders.BeginFilesWrite(txCtx, in.ProjectID, in.Slug); err != nil {
			return err
		}
		export, err := uc.export(txCtx, in.ProjectID, in.Slug)
		if err != nil {
			return err
		}
		files, err := uc.d.Folders.Files(txCtx, in.ProjectID, in.Slug)
		if err != nil {
			return err
		}
		if err := uc.overwritable(txCtx, in, files); err != nil {
			return err
		}
		out = overwriteReport(in.Slug, files, export)
		if !in.Confirm {
			return nil
		}
		out.Written = true
		return uc.d.Folders.OverwriteFiles(txCtx, in.ProjectID, in.Slug, export, in.Seen, uc.d.Clock.Now())
	})
	if err != nil {
		return nil, err
	}
	if out.Written {
		uc.d.Log.Info(ctx, "map files overwritten", "project_id", in.ProjectID, "map", in.Slug, "replaced", out.Replaced)
	}
	return out, nil
}

// overwritable — правки файла правок на диске есть в журнале базы; файла правок нет — перезаписать можно.
func (uc *Usecase) overwritable(ctx context.Context, in OverwriteMapFilesInput, files []DiskFile) error {
	i := slices.IndexFunc(files, func(f DiskFile) bool { return f.Name == layerFile(in.Slug, "map.changes.yaml") })
	if i < 0 || files[i].Absent {
		return nil
	}
	inFile, err := uc.d.Journal.FileJournal(ctx, in.ProjectID, in.Slug, files[i].Data)
	if err != nil {
		return err
	}
	base, err := uc.d.Journal.Changes(ctx, in.ProjectID, in.Slug)
	if err != nil {
		return err
	}
	if !canOverwrite(inFile.Changes, base) {
		return ErrOverwriteNotAllowed
	}
	return nil
}

// overwriteReport — что станет с файлами папки карты slug: файл слоя, файлы комментариев, правок и находок заменят
// выгрузка базы export (журнала или веток в базе нет — такой файл не пишут; записей находок нет — файл находок уходит,
// его содержимое пропадёт), остальные файлы остаются как есть.
func overwriteReport(slug string, files []DiskFile, export MapExport) *OverwriteReport {
	out := &OverwriteReport{Replaced: []string{}, Files: make([]OverwriteFile, len(files))}
	for i, f := range files {
		state := FileKeep
		switch {
		case f.Name == layerFile(slug, "map.yaml"):
			state = fileState(f, export.Source)
		case f.Name == layerFile(slug, "map.comments.yaml") && export.Comments != nil:
			state = fileState(f, export.Comments)
		case f.Name == layerFile(slug, "map.changes.yaml") && export.Changes != nil:
			state = fileState(f, export.Changes)
		case f.Name == layerFile(slug, "map.findings.yaml") && export.Findings == nil:
			state = goneState(f)
		case f.Name == layerFile(slug, "map.findings.yaml"):
			state = fileState(f, export.Findings)
		}
		if state == FileReplace {
			out.Replaced = append(out.Replaced, f.Name)
		}
		out.Files[i] = OverwriteFile{Fingerprint: Fingerprint{Name: f.Name, SHA256: f.SHA256}, State: state}
	}
	return out
}

// fileState — что станет с файлом диска f, когда на его место ляжет data.
func fileState(f DiskFile, data []byte) string {
	switch {
	case f.Absent:
		return FileCreate
	case bytes.Equal(f.Data, data):
		return FileSame
	}
	return FileReplace
}

// goneState — что станет с файлом диска f, которого быть не должно: его нет — уже такой, есть — пропадёт.
func goneState(f DiskFile) string {
	if f.Absent {
		return FileSame
	}
	return FileReplace
}

// layerFile — файл name папки карты slug от корня форка.
func layerFile(slug, name string) string { return "docs/xpm/" + slug + "/" + name }
