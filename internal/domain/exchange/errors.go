package exchange

import "errors"

var (
	ErrNotFound = errors.New("exchange: project not found")
	// ErrMapNotFound — карты нет в базе проекта: её нет в форке или она не загружена.
	ErrMapNotFound = errors.New("exchange: map not found")
	// ErrStrategyUnavailable — папка проектов не задана, форк проекта пропал, вне её или не читается.
	ErrStrategyUnavailable = errors.New("exchange: strategy unavailable")
	// ErrFormatVersionMismatch — формат слоя или общего контекста в форке не тот, что знают приложение и утилита образа.
	ErrFormatVersionMismatch = errors.New("exchange: layer format unknown to the application")
	// ErrLayerCheckFailed — утилита слоя нашла в карте ошибки: карта в базу не попала.
	ErrLayerCheckFailed = errors.New("exchange: layer check found errors in the map")
	// ErrLayerUtilityFailed — утилита слоя не отработала: сбой, таймаут или вывод не по контракту.
	ErrLayerUtilityFailed = errors.New("exchange: layer utility failed")
	// ErrInvalidMapFiles — файлы карты не по схемам слоя, битая ссылка внутри карты или файл не читается.
	ErrInvalidMapFiles = errors.New("exchange: map files are not by the layer schemas")
	// ErrFilesChanged — файлы карты менялись, пока шла загрузка, или папку карты загрузил другой запрос.
	ErrFilesChanged = errors.New("exchange: map files changed while loading")
	// ErrAgentEditsDisabled — правку карты от агента кабинет не принимает: разбора его правок ещё нет.
	ErrAgentEditsDisabled = errors.New("exchange: agent edits are not accepted yet")
	// ErrRequestReused — ключ запроса уже записан с правкой другого тела: повтор шлёт то же действие, адрес, поле и
	// значение.
	ErrRequestReused = errors.New("exchange: request id reused for another edit")
	// ErrInvalidRequestID — ключ запроса правки не UUID.
	ErrInvalidRequestID = errors.New("exchange: request id is not a UUID")
	// ErrNoSignature — учётной записи вызывающего нет: правку нечем подписать.
	ErrNoSignature = errors.New("exchange: no signature")
	// ErrVersionAhead — версия, с которой видели карту, больше версии её журнала: такого вида не было.
	ErrVersionAhead = errors.New("exchange: expected version ahead of the map journal")
	// ErrChangeNotFound — правки с таким номером в журнале карты нет.
	ErrChangeNotFound = errors.New("exchange: change not found")
	// ErrChangeDecided — столкновение уже разобрали.
	ErrChangeDecided = errors.New("exchange: change already decided")
	// ErrChangeNotPending — правка не столкновение: разбирать нечего.
	ErrChangeNotPending = errors.New("exchange: change is not a pending collision")
	// ErrAgentCannotDecide — столкновение разбирает только человек.
	ErrAgentCannotDecide = errors.New("exchange: only a person decides a change")
	// ErrElementLocked — элемент правки — в неразобранной правке, столкновении или правке агента: его меняет только её
	// разбор.
	ErrElementLocked = errors.New("exchange: element of a pending change")
	// ErrReadOnly — карта только для чтения.
	ErrReadOnly = errors.New("exchange: map is read-only")
	// ErrFilesDiverged — файлы карты изменились или пропали мимо приложения: запись ждёт загрузки или перезаписи.
	ErrFilesDiverged = errors.New("exchange: map files changed outside the application")
	// ErrStaleView — вид карты открыт до её последней загрузки.
	ErrStaleView = errors.New("exchange: map view older than the last load")
	// ErrInvalidEdit — действие не по виду: адрес не этой карты, поле адреса или статус карты, значение не той формы.
	ErrInvalidEdit = errors.New("exchange: invalid edit")
	// ErrElementNotFound — элемента или поля правки в карте нет.
	ErrElementNotFound = errors.New("exchange: element not found")
	// ErrIDTaken — id нового элемента есть в карте или был в её журнале.
	ErrIDTaken = errors.New("exchange: id taken")
	// ErrNothingChanged — правка не меняет карту.
	ErrNothingChanged = errors.New("exchange: the edit changes nothing")
	// ErrMapStable — карта устойчивая: её правят, когда вернут в работу.
	ErrMapStable = errors.New("exchange: map is stable")
	// ErrEditCheckFailed — утилита слоя нашла ошибки в карте после правки: правка не записана.
	ErrEditCheckFailed = errors.New("exchange: layer check found errors in the edited map")
	// ErrInvalidResult — после правки карта не по схеме слоя.
	ErrInvalidResult = errors.New("exchange: the edited map is not by the layer schema")
	// ErrBrokenReference — правка рвёт ссылку внутри карты: на удаляемое ссылаются или новое ссылается на то, чего нет.
	ErrBrokenReference = errors.New("exchange: the edit breaks a reference inside the map")
	// ErrLinkExists — между этими узлами линия уже есть.
	ErrLinkExists = errors.New("exchange: link exists")
	// ErrElementChanged — элемент отменяемой правки изменили после неё.
	ErrElementChanged = errors.New("exchange: element changed after the edit")
	// ErrOverwriteNotAllowed — в файле правок карты есть правки, которых нет в журнале базы: перезапись их стёрла бы.
	ErrOverwriteNotAllowed = errors.New("exchange: the files hold changes the base does not have")
	// ErrFileNotFound — файла с таким именем нет среди файлов папки карты или его нет на диске.
	ErrFileNotFound = errors.New("exchange: map file not found")
	// ErrUnreadableFile — файл папки карты не прочесть текстом: ссылка, не обычный файл, сверх предела или не UTF-8.
	ErrUnreadableFile = errors.New("exchange: map file is not readable as text")
	// ErrPreviewStale — файлы карты изменились после показа перезаписи, или показа не было.
	ErrPreviewStale = errors.New("exchange: map files changed since the overwrite preview")
	// ErrUndoUnavailable — отменяют не свою последнюю правку на карте.
	ErrUndoUnavailable = errors.New("exchange: only the last own edit is undone")
	// ErrLoadNotAllowed — загрузить файлы карты нельзя, только перезаписать: в файлах нет правок базы или файла карты.
	ErrLoadNotAllowed = errors.New("exchange: the files lack changes of the base")
	// ErrJournalDiverged — в журнале базы и в файле правок есть правки, которых нет в другом: нужно слияние.
	ErrJournalDiverged = errors.New("exchange: the journals of the base and the files diverged")
	// ErrPendingElementChanged — мимо журнала изменён элемент неразобранной правки: его меняет только её разбор.
	ErrPendingElementChanged = errors.New("exchange: an element of a pending change changed in the files")
	// ErrPendingOrderChanged — перенос переставляет дорожки, а неразобранная правка их тоже переставляет.
	ErrPendingOrderChanged = errors.New("exchange: lanes of a pending move reordered in the files")
	// ErrLoadPreviewStale — файлы карты изменились после показа загрузки, или показа не было.
	ErrLoadPreviewStale = errors.New("exchange: map files changed since the load preview")
	// ErrCommentNotFound — ветки комментариев с таким номером в карте нет или она удалена.
	ErrCommentNotFound = errors.New("exchange: comment thread not found")
	// ErrInvalidPost — запись комментария не по схеме: пустой текст, адрес не этой карты или элемента на карте нет, поле
	// не первого уровня схемы вида.
	ErrInvalidPost = errors.New("exchange: invalid comment post")
	// ErrAlreadyResolved — ветку решают, а она уже решена.
	ErrAlreadyResolved = errors.New("exchange: comment thread already resolved")
	// ErrNotResolved — ветку открывают снова, а она не решена.
	ErrNotResolved = errors.New("exchange: comment thread not resolved")
	// ErrRestoreUnavailable — удалённую ветку не вернуть: загрузка карты из файлов заменила ветки.
	ErrRestoreUnavailable = errors.New("exchange: deleted comment thread is gone")
	// ErrProjectArchived — проект в архиве на этом устройстве: его карты только читают.
	ErrProjectArchived = errors.New("exchange: project is archived")
	// ErrInvalidMap — новая карта не по схеме слоя или из её названия не выходит адрес.
	ErrInvalidMap = errors.New("exchange: the new map is not by the layer schema")
	// ErrFindingInvalid — прогон аудита или ответ на находку не по форме: аудит не скилл аудита, лучей нет, луч check или
	// луч находки вне лучей прогона, тяжесть или текст не по форме, повтор ключа, сверх предела; прогон, который
	// помощник слияния не сливает.
	ErrFindingInvalid = errors.New("exchange: invalid findings run or answer")
	// ErrFindingNotFound — находки с таким ключом у карты нет.
	ErrFindingNotFound = errors.New("exchange: finding not found")
	// ErrFindingWhyRequired — «принята» или «ложная» без причины.
	ErrFindingWhyRequired = errors.New("exchange: finding answer without a reason")
	// ErrFindingAnswerNotAllowed — ответ на ошибку проверки карты или на правило с признаком act: их закрывает правка
	// карты или действие.
	ErrFindingAnswerNotAllowed = errors.New("exchange: the finding is not closed by an answer")
)
