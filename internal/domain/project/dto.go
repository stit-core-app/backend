package project

// ConnectProjectInput — организация форка, имя заказчика, путь к форку на этом устройстве и описание проекта (пусто — без
// описания).
type ConnectProjectInput struct {
	Org         string
	Name        string
	Strategy    string
	Description string
}

// ProjectCard — проект в перечне проектов: описание (пусто — его нет), сколько карт в работе, неразобранные правки по
// всем картам и время последней правки по картам строкой, как в файле (правок нет — пусто).
// ProjectList — страница перечня проектов: карточки, сколько проектов под отбором и сколько всех проектов в работе и в
// архиве — вкладки перечня.
type ProjectList struct {
	Cards  []ProjectCard
	Total  int
	Counts StateCounts
}

// StateCounts — сколько проектов устройства в работе и в архиве.
type StateCounts struct {
	Active   int
	Archived int
}

type ProjectCard struct {
	Project      *Project
	Description  string
	Maps         int
	Pending      int
	LastChangeAt string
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
