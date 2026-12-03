package xpm

import "regexp"

// FormatVersion — номер формата файла карты (xpm в map.yaml), который знает приложение.
const FormatVersion = 4

// maxSlugLen — предел имени папки карты; его же держит папка карты домена project.
const maxSlugLen = 100

// slugPattern — папка карты в docs/xpm, как её называет утилита слоя; idPattern — id части карты по схеме слоя.
var (
	slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	idPattern   = regexp.MustCompile(`^[0-9A-Za-zА-Яа-яЁё][0-9A-Za-zА-Яа-яЁё._-]*$`)
)

// nodeTypes — виды узла: от вида зависит адрес узла.
var nodeTypes = []string{"point", "trigger", "event"}

// listKinds — виды элементов карты со своим адресом; nodeLetters — буква перед номером узла по виду: у точки её нет.
var (
	listKinds   = []string{"lane", "stage", "channel", "point", "trigger", "event", "zone", "corridor"}
	nodeLetters = map[string]string{"point": "", "trigger": "Т", "event": "С"}
)

// Действия правки карты — slug словаря действий продукта.
const (
	ActionAdd     = "add"
	ActionEdit    = "edit"
	ActionRemove  = "remove"
	ActionConnect = "connect"
	ActionMove    = "move"
	ActionUndo    = "undo"
	ActionConfirm = "confirm"
)

// linkFlow — вид линии тока: две линии тока одной пары в разные стороны — возврат, а не повтор.
const linkFlow = "ток"

// placeFields — поля места узла: дорожка, ряд и столбец; idLetters — буква перед номером зоны и коридора.
var (
	placeFields = []string{"lane", "row", "at"}
	idLetters   = map[string]string{"zone": "z", "corridor": "k"}
)

// Имя латиницей — по правилу утилиты слоя (xpm.py, slugify): транслит, остальное — «_», до maxLatin знаков.
const maxLatin = 24

var (
	notLatin = regexp.MustCompile(`[^a-z0-9]+`)
	translit = map[rune]string{
		'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh", 'з': "z", 'и': "i", 'й': "y",
		'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f",
		'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch", 'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
	}
)

// mapStatuses — статус карты в паспорте.
var mapStatuses = []string{"draft", "stable"}
