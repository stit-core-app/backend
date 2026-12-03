package project

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Access — доступ к карте папки: карта «только чтение» не принимает записей.
type Access string

const (
	AccessEditable Access = "editable"
	AccessReadOnly Access = "read-only"
)

// Sync — файлы карты против базы: в порядке, отстают от базы, изменены мимо приложения, их нет на диске.
type Sync string

const (
	SyncOK      Sync = "ok"
	SyncBehind  Sync = "behind"
	SyncChanged Sync = "changed"
	SyncMissing Sync = "missing"
)

// FilesWrite — пишет ли приложение файлы папки карты на этом устройстве: да, папка закрыта для записи, форка нет.
type FilesWrite string

const (
	FilesWriteOpen        FilesWrite = "open"
	FilesWriteClosed      FilesWrite = "closed"
	FilesWriteUnavailable FilesWrite = "unavailable"
)

// Fingerprint — отпечаток файла карты: путь от корня форка и sha256 содержимого; пустой SHA256 — файла нет.
type Fingerprint struct {
	Name   string
	SHA256 string
}

// MapFile — файл карты на диске: путь от корня форка и содержимое; Absent — файла нет.
type MapFile struct {
	Name   string
	Data   []byte
	Absent bool
}

// Fingerprints — отпечатки файлов по порядку: sha256 содержимого, у файла, которого нет, — без хэша.
func Fingerprints(files []MapFile) []Fingerprint {
	out := make([]Fingerprint, 0, len(files))
	for _, file := range files {
		fp := Fingerprint{Name: file.Name}
		if !file.Absent {
			sum := sha256.Sum256(file.Data)
			fp.SHA256 = hex.EncodeToString(sum[:])
		}
		out = append(out, fp)
	}
	return out
}

// Finding — находка утилиты слоя по карте: правило, тяжесть (error, warning, info), текст, файл, адрес элемента и
// поле; адреса или поля нет — пусто.
type Finding struct {
	Code     string
	Severity string
	Message  string
	File     string
	Ref      string
	Field    string
}

// Rule — правило реестра утилиты слоя: код, тяжесть (error, warning, info) и признак act — находку правила закрывает
// действие, а не решение человека.
type Rule struct {
	Code     string
	Severity string
	Act      bool
}

// LoadStamp — отметка загрузки, которая что-то изменила: кто и когда. Вид карты, открытый до неё, устарел.
type LoadStamp struct {
	By string
	At time.Time
}

// MapFolder — папка одной карты в стратегии: доступ, отпечатки файлов, записанных или загруженных последними, счётчики
// записей в базе, отметка загрузки и время записи файлов. Revision растёт с каждой записью в карту, WrittenRevision —
// при каком Revision файлы записаны или загружены: меньше — в базе есть записи, которых нет в файлах. WrittenAt — когда
// файлы последний раз записаны из базы, nil — не записывались. FilesWrite — пишет ли приложение файлы папки на этом
// устройстве: его считают при чтении перечня, в базе его нет.
type MapFolder struct {
	ID              string
	ProjectID       string
	Slug            string
	Access          Access
	ReadOnlyReason  string
	Files           []Fingerprint
	Revision        int
	WrittenRevision int
	Loaded          *LoadStamp
	WrittenAt       *time.Time
	Sync            Sync
	FilesWrite      FilesWrite
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// slugPattern — папка карты в docs/xpm, как её называет утилита слоя.
var slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// MapFiles — файлы карты slug от корня форка, кроме читаемого map.md (его собирает утилита): файл слоя и файлы общего
// контекста в папке карты, подготовка и учёт записей встреч — в ветке state.
func MapFiles(slug string) []string {
	layer, state := "docs/xpm/"+slug+"/", ".claude/skills/entrypoint/state/xpm/"+slug+"/"
	return []string{
		layer + "map.yaml", layer + "map.comments.yaml", layer + "map.changes.yaml", layer + "map.marks.yaml",
		layer + "map.findings.yaml", state + "prep.yaml", state + "transcripts.yaml",
	}
}

// FolderFiles — файлы папки карты для показа: файлы карты по порядку MapFiles и читаемый map.md сразу после файла слоя.
func FolderFiles(slug string) []string {
	return slices.Insert(MapFiles(slug), 1, "docs/xpm/"+slug+"/map.md")
}

// BrowsedFolder — папка карты для показа: папка со сверкой с диском, корень форка у человека (Project.Root) и файлы
// папки по порядку FolderFiles.
type BrowsedFolder struct {
	Folder *MapFolder
	Root   string
	Files  []FolderFile
}

// FolderFile — файл папки карты для показа: файл диска, время его изменения и sha256 содержимого. Unreadable — файл
// есть, но не прочитан (ссылка, не обычный файл, сверх предела, нет прав), Tracked — у папки есть отпечаток этого файла
// (у map.md его нет), Changed — на диске не то, что приложение записало или загрузило.
type FolderFile struct {
	MapFile
	ModTime    time.Time
	SHA256     string
	Unreadable bool
	Tracked    bool
	Changed    bool
}

// unreadable — отпечаток непрочитанного файла для сверки: он не совпадёт ни с одним записанным, и папка видит
// изменение.
const unreadable = "unreadable"

// NewMapFolder — папка карты при первой загрузке: файлов ещё нет, счётчики — 0, состояние — в порядке. Причина есть ровно
// у «только чтение».
func NewMapFolder(projectID, slug string, access Access, reason string) (*MapFolder, error) {
	switch {
	case len(slug) > maxSlugLen || !slugPattern.MatchString(slug):
		return nil, ErrInvalidMapFolder
	case access != AccessEditable && access != AccessReadOnly:
		return nil, ErrInvalidMapFolder
	case (access == AccessReadOnly) != (strings.TrimSpace(reason) != ""),
		utf8.RuneCountInString(reason) > maxNameLen, strings.ContainsRune(reason, 0):
		return nil, ErrInvalidMapFolder
	}
	return &MapFolder{ProjectID: projectID, Slug: slug, Access: access, ReadOnlyReason: reason, Files: []Fingerprint{}, Sync: SyncOK}, nil
}

// Holds — файл name папки карты лежал при последней загрузке или записи: у папки есть его отпечаток с содержимым.
func (f *MapFolder) Holds(name string) bool {
	return slices.ContainsFunc(f.Files, func(fp Fingerprint) bool { return fp.Name == "docs/xpm/"+f.Slug+"/"+name && fp.SHA256 != "" })
}

// Ref — адрес карты целиком по канону слоёв методов.
func (f *MapFolder) Ref() string { return "xpm:map:" + f.Slug }

// Comparison — диск против записанного: Missing — файла слоя нет; Changed — файлы, чей отпечаток другой, по порядку
// диска.
type Comparison struct {
	Missing bool
	Changed []string
}

// Compare сверяет отпечатки диска с записанными: файл, которого не было и он появился, и файл, который пропал, — тоже
// изменения. Состояние не меняется.
func (f *MapFolder) Compare(actual []Fingerprint) Comparison {
	layer := MapFiles(f.Slug)[0]
	c := Comparison{Changed: []string{}}
	for _, a := range actual {
		i := slices.IndexFunc(f.Files, func(r Fingerprint) bool { return r.Name == a.Name })
		// Файла слоя нет: пропал, если папка его знала; у новой карты его кладёт первая запись файлов.
		c.Missing = c.Missing || a.Name == layer && a.SHA256 == "" && i >= 0
		if i < 0 && a.SHA256 != "" || i >= 0 && f.Files[i].SHA256 != a.SHA256 {
			c.Changed = append(c.Changed, a.Name)
		}
	}
	return c
}

// Browse — файлы папки для показа со сверкой: sha256, есть ли у папки отпечаток файла и изменился ли файл против него.
// Состояние папки — по сверке файлов карты, как перед записью; в базу его пишет не Browse.
func (f *MapFolder) Browse(files []FolderFile) []FolderFile {
	tracked := MapFiles(f.Slug)
	out := slices.Clone(files)
	prints := []Fingerprint{}
	for i := range out {
		fp := Fingerprints([]MapFile{out[i].MapFile})[0]
		out[i].SHA256, out[i].Tracked = fp.SHA256, slices.Contains(tracked, fp.Name)
		if out[i].Unreadable {
			out[i].SHA256, fp.SHA256 = "", unreadable
		}
		if out[i].Tracked {
			prints = append(prints, fp)
		}
	}
	c := f.Compare(prints)
	for i := range out {
		out[i].Changed = slices.Contains(c.Changed, out[i].Name)
	}
	f.NoteDisk(c)
	return out
}

// NoteDisk отмечает итог сверки: нет файла слоя — нет файлов, есть изменения — изменены, иначе — отстают, если в базе
// есть записи, которых нет в файлах, или в порядке.
func (f *MapFolder) NoteDisk(c Comparison) {
	switch {
	case c.Missing:
		f.Sync = SyncMissing
	case len(c.Changed) > 0:
		f.Sync = SyncChanged
	case f.WrittenRevision < f.Revision:
		f.Sync = SyncBehind
	default:
		f.Sync = SyncOK
	}
}

// RecordLoaded запоминает загруженные файлы: их отпечатки и отметка загрузки — новые, файлы совпадают с базой. Зовут
// его, только когда загрузка что-то изменила: повтор тех же файлов не трогает ни папку, ни отметку.
func (f *MapFolder) RecordLoaded(files []Fingerprint, stamp LoadStamp) error {
	if strings.TrimSpace(stamp.By) == "" || utf8.RuneCountInString(stamp.By) > maxNameLen || strings.ContainsRune(stamp.By, 0) ||
		stamp.At.IsZero() {
		return ErrInvalidMapFolder
	}
	f.Files = slices.Clone(files)
	f.Loaded = &stamp
	f.WrittenRevision = f.Revision
	f.Sync = SyncOK
	return nil
}

// GateWrite — можно ли писать в карту проекта, в который пишут (projectWritable), с вида, открытого после загрузки seen
// (nil — загрузки не было): проект в архиве — ErrProjectArchived, только для чтения — ErrReadOnly, файлы изменились или
// пропали — ErrFilesChanged, вид открыт до последней загрузки — ErrStaleView.
func (f *MapFolder) GateWrite(projectWritable bool, seen *time.Time) error {
	switch {
	case !projectWritable:
		return ErrProjectArchived
	case f.Access == AccessReadOnly:
		return ErrReadOnly
	case f.Sync == SyncChanged || f.Sync == SyncMissing:
		return ErrFilesChanged
	case (f.Loaded == nil) != (seen == nil) || f.Loaded != nil && !sameLoad(f.Loaded.At, *seen):
		return ErrStaleView
	}
	return nil
}

// sameLoad — та же отметка загрузки до миллисекунды: кабинет вправе провести её через Date JS.
func sameLoad(at, seen time.Time) bool {
	d := at.Sub(seen)
	return d < time.Millisecond && d > -time.Millisecond
}

// Pristine — папку карты не трогали после загрузки приложением loader: записей в карту не было, приложение в файлы
// папки не писало, последняя загрузка — его, файлы карты на диске disk — те, что загружены (нет файла слоя или файл
// другой — трогали).
func (f *MapFolder) Pristine(loader string, disk []Fingerprint) bool {
	c := f.Compare(disk)
	return f.Revision == 0 && f.WrittenAt == nil && f.Loaded != nil && f.Loaded.By == loader && !c.Missing && len(c.Changed) == 0
}

// Behind — в базе есть записи, которых нет в файлах.
func (f *MapFolder) Behind() bool { return f.WrittenRevision < f.Revision }

// CompareWrite — сверка диска перед записью файлов written: файл, совпавший с записанным или с тем, что пишется, — не
// изменение, так запись, прерванная между переименованиями, не останавливает следующую. Состояние не меняется.
func (f *MapFolder) CompareWrite(disk, written []Fingerprint) Comparison {
	c := f.Compare(disk)
	c.Changed = slices.DeleteFunc(c.Changed, func(name string) bool {
		return slices.Contains(written, disk[slices.IndexFunc(disk, func(d Fingerprint) bool { return d.Name == name })])
	})
	return c
}

// AdoptWritten — файлы диска, совпавшие с тем, что пишет приложение (written), записало оно: их отпечатки —
// записанные. Так файлы, которые легли на диск, а их запись не отметилась у папки, не выглядят изменением мимо
// приложения и для записи после этой.
func (f *MapFolder) AdoptWritten(disk, written []Fingerprint) {
	for _, d := range disk {
		i := slices.IndexFunc(f.Files, func(r Fingerprint) bool { return r.Name == d.Name })
		switch {
		case !slices.Contains(written, d):
		case i >= 0:
			f.Files[i] = d
		default:
			f.Files = append(f.Files, d)
		}
	}
}

// RecordWritten запоминает запись файлов из базы в момент at: отпечатки — диска, где файлы written — новые, файлы
// догнали базу.
func (f *MapFolder) RecordWritten(disk, written []Fingerprint, at time.Time) {
	f.Files = slices.Clone(disk)
	for i, d := range f.Files {
		if j := slices.IndexFunc(written, func(w Fingerprint) bool { return w.Name == d.Name }); j >= 0 {
			f.Files[i] = written[j]
		}
	}
	f.WrittenRevision = f.Revision
	f.WrittenAt = &at
	f.Sync = SyncOK
}

// NoteWrite — в карту записали: счётчик записей растёт, файлы отстают от базы.
func (f *MapFolder) NoteWrite() {
	f.Revision++
	f.Sync = SyncBehind
}
