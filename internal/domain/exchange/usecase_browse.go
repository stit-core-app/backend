package exchange

import (
	"context"
	"path"
	"slices"
	"unicode/utf8"
)

// fileKind — файл папки карты на экране «Файлы»: папка дерева, роль и кто его пишет.
type fileKind struct {
	group, role, writer string
}

// fileKinds — файлы папки карты по имени. Порядок дерева — порядок файлов папки из Folders.Browse.
var fileKinds = map[string]fileKind{
	"map.yaml":          {GroupMap, "map", WriterApp},
	"map.md":            {GroupMap, "map-text", WriterAppBuild},
	"map.comments.yaml": {GroupMap, "comments", WriterAgent},
	"map.changes.yaml":  {GroupMap, "changes", WriterApp},
	"map.marks.yaml":    {GroupMap, "marks", WriterAgent},
	"map.findings.yaml": {GroupMap, "findings", WriterFindings},
	"prep.yaml":         {GroupPrep, "prep", WriterAgent},
	"transcripts.yaml":  {GroupPrep, "transcripts", WriterAgent},
}

// ListMapFiles — файлы карты slug проекта в стратегии для экрана «Файлы»: папка карты с состоянием файлов по сверке с
// диском и дерево — папки с файлами по порядку: роль, кто пишет, размер, время изменения и состояние записи. Только
// чтение: папку в базе показ не меняет.
func (uc *Usecase) ListMapFiles(ctx context.Context, projectID, slug string) (*MapFilesView, error) {
	if err := uc.authorizeRead(ctx); err != nil {
		return nil, err
	}
	ff, err := uc.browse(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	heads, err := uc.d.MapRead.Heads(ctx, projectID, []string{slug})
	if err != nil {
		return nil, err
	}
	out := &MapFilesView{Slug: slug, Name: heads[slug].Name, Root: ff.Root, Folder: ff.Folder, Groups: []FileGroup{}}
	for _, f := range ff.Files {
		group := fileKinds[path.Base(f.Name)].group
		if n := len(out.Groups); n == 0 || out.Groups[n-1].ID != group {
			out.Groups = append(out.Groups, FileGroup{ID: group, Files: []MapFileInfo{}})
		}
		last := &out.Groups[len(out.Groups)-1]
		last.Files = append(last.Files, fileInfo(ff, f))
	}
	return out, nil
}

// GetMapFile — файл name папки карты slug проекта текстом: сведения, как в ListMapFiles, и содержимое. Имени нет среди
// файлов папки или файла нет на диске — ErrFileNotFound, файл не в UTF-8 — ErrUnreadableFile.
func (uc *Usecase) GetMapFile(ctx context.Context, projectID, slug, name string) (*MapFileContent, error) {
	if err := uc.authorizeRead(ctx); err != nil {
		return nil, err
	}
	if _, ok := fileKinds[name]; !ok {
		return nil, ErrFileNotFound
	}
	ff, err := uc.browse(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(ff.Files, func(f BrowseFile) bool { return path.Base(f.Name) == name })
	if i < 0 || ff.Files[i].Absent {
		return nil, ErrFileNotFound
	}
	info := fileInfo(ff, ff.Files[i])
	if info.State == FileUnreadable {
		return nil, ErrUnreadableFile
	}
	return &MapFileContent{MapFileInfo: info, Text: string(ff.Files[i].Data)}, nil
}

// browse — папка карты и файлы её папки: нет проекта или карты — как у GetMap.
func (uc *Usecase) browse(ctx context.Context, projectID, slug string) (*FolderFiles, error) {
	folders, err := uc.d.Folders.List(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(folders, func(f Folder) bool { return f.Slug == slug }) {
		return nil, ErrMapNotFound
	}
	return uc.d.Folders.Browse(ctx, projectID, slug)
}

// fileInfo — сведения о файле f папки ff: размер и время изменения — только у прочитанного файла.
func fileInfo(ff *FolderFiles, f BrowseFile) MapFileInfo {
	kind := fileKinds[path.Base(f.Name)]
	info := MapFileInfo{
		Name: path.Base(f.Name), Path: f.Name, Role: kind.role, Writer: kind.writer, Exists: !f.Absent, SHA256: f.SHA256,
		State: writeState(ff.Behind, f, kind.writer),
	}
	if !f.Absent && !f.Unreadable {
		size, at := int64(len(f.Data)), f.ModTime
		info.Size, info.Modified = &size, &at
	}
	return info
}

// writeState — состояние записи файла f: нет файла, не прочесть текстом, нет отпечатка, изменён в обход; файл, который
// пишет кабинет, — после правок или находок, — записан или ждёт записи, когда база впереди (behind); остальные пишет не
// кабинет.
func writeState(behind bool, f BrowseFile, writer string) string {
	switch {
	case f.Absent:
		return FileMissing
	case f.Unreadable || !utf8.Valid(f.Data):
		return FileUnreadable
	case !f.Tracked:
		return FileUnchecked
	case f.Changed:
		return FileChanged
	case writer != WriterApp && writer != WriterFindings:
		return FileOutside
	case behind:
		return FileBehind
	}
	return FileWritten
}
