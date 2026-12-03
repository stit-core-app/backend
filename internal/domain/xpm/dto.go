package xpm

// EditMapInput — действие над картой slug проекта и журнал для сборки карты: элементы действующих правок по порядку и
// адреса всех элементов, какие в нём были, — id нового элемента не берёт ни один из них; View — элементы, с которых
// собирается карта, какой её видел автор (PlanView).
type EditMapInput struct {
	ProjectID string
	Slug      string
	Edit      Edit
	Journal   []Item
	Taken     []string
	View      []Item
}

// Edited — итог правки: перенос из файлов, который ложится в журнал перед ней (пусто — журнал объяснял карту),
// элементы правки и карта после неё — проверенная, к записи в базу.
type Edited struct {
	Pull  []Item
	Items []Item
	Map   *Map
}

// LoadDiff — что загрузка файла карты сделает с картой в базе: перенос — чем файл отличается от карты по журналу
// файлов, — и потери: удаления элементов и полей карты базы, которых в файле нет.
type LoadDiff struct {
	Transfer []Item
	Losses   []Item
}

// NewMapInput — новая карта по окну «Добавить карту»: название процесса и модальность, первый участник (пусто —
// «Потребитель»), цель картирования, граница, контекст создания и парная карта другой модальности; пустое поле паспорта
// в карту не идёт.
type NewMapInput struct {
	Name     string
	Modality string
	Actor    string
	Purpose  string
	Start    string
	End      string
	Context  string
	Pair     string
}

// Created — новая карта: адрес, элементы первой правки её журнала — карта целиком — и карта для SaveMap.
type Created struct {
	Slug  string
	Items []Item
	Map   *Map
}
