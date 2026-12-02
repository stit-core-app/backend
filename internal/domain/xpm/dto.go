package xpm

// EditMapInput — действие над картой slug проекта и журнал для сборки карты: элементы действующих правок по порядку и
// адреса всех элементов, какие в нём были, — id нового элемента не берёт ни один из них.
type EditMapInput struct {
	ProjectID string
	Slug      string
	Edit      Edit
	Journal   []Item
	Taken     []string
}

// Edited — итог правки: перенос из файлов, который ложится в журнал перед ней (пусто — журнал объяснял карту),
// элементы правки и карта после неё — проверенная, к записи в базу.
type Edited struct {
	Pull  []Item
	Items []Item
	Map   *Map
}
