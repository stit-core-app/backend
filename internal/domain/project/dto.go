package project

// ConnectProjectInput — организация форка, имя заказчика и путь к форку на этом устройстве.
type ConnectProjectInput struct {
	Org      string
	Name     string
	Strategy string
}

// SyncOutcome — что обмен с файлами сделал с папкой карты: завёл её при первой загрузке или загрузил файлы.
type SyncOutcome string

const (
	OutcomeNew    SyncOutcome = "new"
	OutcomeLoaded SyncOutcome = "loaded"
)

// RecordMapFolderSyncInput — исход обмена с папкой карты slug проекта: у новой папки — доступ и причина «только
// чтение», у загрузки — отпечатки загруженных файлов и отметка загрузки.
type RecordMapFolderSyncInput struct {
	ProjectID string
	Slug      string
	Outcome   SyncOutcome
	Access    Access
	Reason    string
	Files     []Fingerprint
	Stamp     LoadStamp
}
