package http

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/platform/authgate"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
	"git.stit.tech/stit-core/golibinfra/httpkit"
)

type Usecase interface {
	LoadProject(ctx context.Context, projectID string) (*exchange.LoadReport, error)
	ListMaps(ctx context.Context, projectID string, page paging.Page) ([]exchange.MapCard, int, error)
	CreateMap(ctx context.Context, in exchange.CreateMapInput) (*exchange.MapCard, error)
	GetMap(ctx context.Context, projectID, slug string) (*exchange.MapView, error)
	EditMap(ctx context.Context, in exchange.EditMapInput) (*exchange.EditMapOutput, error)
	DecideMapChange(ctx context.Context, in exchange.DecideMapInput) (*exchange.DecideMapOutput, error)
	OverwriteMapFiles(ctx context.Context, in exchange.OverwriteMapFilesInput) (*exchange.OverwriteReport, error)
	ListMapFiles(ctx context.Context, projectID, slug string) (*exchange.MapFilesView, error)
	GetMapFile(ctx context.Context, projectID, slug, name string) (*exchange.MapFileContent, error)
	ListMapChanges(ctx context.Context, projectID, slug string, filter exchange.ChangeFilter, page paging.Page) (*exchange.MapChanges, error)
	ListMapComments(ctx context.Context, projectID, slug string, filter exchange.CommentFilter) (*exchange.MapComments, error)
	PostComment(ctx context.Context, in exchange.PostCommentInput) (*exchange.CommentThread, error)
	ReplyComment(ctx context.Context, in exchange.ReplyCommentInput) (*exchange.CommentThread, error)
	SetCommentState(ctx context.Context, in exchange.CommentStateInput) (*exchange.CommentThread, error)
	DeleteComment(ctx context.Context, in exchange.CommentRefInput) error
	RestoreComment(ctx context.Context, in exchange.CommentRefInput) (*exchange.CommentThread, error)
	LoadMapFolder(ctx context.Context, in exchange.LoadMapFolderInput) (*exchange.LoadPlanReport, error)
	ListMapFindings(ctx context.Context, projectID, slug string) (*exchange.FindingsView, error)
	SyncAuditFindings(ctx context.Context, in exchange.SyncFindingsInput) (*exchange.FindingsSync, error)
	AnswerFinding(ctx context.Context, in exchange.AnswerFindingInput) (*exchange.FindingItem, error)
}

type Handler struct {
	uc Usecase
}

func NewHandler(uc Usecase) *Handler { return &Handler{uc: uc} }

func Register(api huma.API, h *Handler) {
	huma.Register(api, loadProjectErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "loadProject",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/load",
		Tags:        []string{"projects"},
		Summary:     "Загрузить карты проекта из файлов форка",
		Description: "Карты форка, которых нет в базе, загружаются из файлов после проверки утилитой слоя, каждая целиком " +
			"или никак; карты в базе не меняются. Ошибка карты останавливает загрузку, повтор начнёт с этой карты.",
	})), h.loadProject)

	huma.Register(api, listMapsErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "listMaps",
		Method:      http.MethodGet,
		Path:        "/api/projects/{id}/maps",
		Tags:        []string{"maps"},
		Summary:     "Карты проекта в базе",
		Description: "Карты, загруженные из файлов форка, страницами: имя, статус, версия журнала правок, доступ и отметка " +
			"загрузки; total — сколько карт всего. default — у карты по умолчанию встроенного проекта stit-core, в " +
			"перечне других проектов её нет.",
	})), h.listMaps)

	huma.Register(api, createMapErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "createMap",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/maps",
		Tags:        []string{"maps"},
		Summary:     "Новая карта проекта",
		Description: "Карта по окну «Добавить карту». Адрес — из названия транслитом в kebab-case до 48 знаков по границе " +
			"слова; адрес, занятый картой проекта в базе или в файлах форка, получает суффикс -2, -3. Паспорт — " +
			"название, модальность и статус draft, а цель, граница, контекст и пара — если заданы; первая дорожка — " +
			"актор actor (по умолчанию «Потребитель»), узлов нет. Первая правка журнала add — карта целиком с подписью " +
			"учётной записи; итог проверяет утилита слоя, папку, журнал и карту база записывает одной транзакцией, " +
			"файлы карты пишет шаг после записи. Ответ — карточка карты, как в listMaps. Повтор ключа request_id с " +
			"тем же телом отдаёт ту же карту; с другим телом — 422 EXCHANGE_REQUEST_ID_REUSED. Проект в архиве — 409 " +
			"EXCHANGE_PROJECT_ARCHIVED.",
	})), h.createMap)

	huma.Register(api, getMapErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "getMap",
		Method:      http.MethodGet,
		Path:        "/api/projects/{id}/maps/{map}",
		Tags:        []string{"maps"},
		Summary:     "Карта проекта целиком",
		Description: "Снимок файла map.yaml как есть, порядок списков, версия, неразобранные правки и занятые ими элементы; " +
			"default — карта по умолчанию встроенного проекта stit-core.",
	})), h.getMap)

	huma.Register(api, editMapErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "editMap",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/maps/{map}/changes",
		Tags:        []string{"maps"},
		Summary:     "Правка карты человеком",
		Description: "Действие над элементом карты — одна правка журнала с подписью учётной записи. Адрес элемента — " +
			"xpm:<вид>:<карта>/<id>, паспорт, линии и легенда — поля xpm:map:<карта>; поле — первого уровня, значение — " +
			"по схеме слоя map.schema.json. add — новый элемент в конце своего списка: адрес вида без id — id даёт " +
			"сервер (узлам — следующий номер вида: 1, Т1, С1; зонам и коридорам — z1, k1; дорожкам, этапам и каналам — " +
			"имя латиницей), value — элемент без id. edit — новое значение поля, null — поле снимается. remove — " +
			"элемент (узел — вместе с его линиями) или поле. connect — линия value {from, to, type, …} в конце поля " +
			"links карты, адрес — карта. move — узел на место value {lane, row, at}: null снимает поле, на другой " +
			"дорожке ряд без нового значения снимается; дорожка — за соседа слева по файлу, value — его id, null — " +
			"первой. undo — отмена своей последней правки на карте, адрес — карта, value — её номер; отмена своего " +
			"разбора (confirm, reject) возвращает разобранной правке прежний статус, а карте — вид до разбора. Ответ — номер, " +
			"статус и элементы правки и версия журнала после неё: у connect — поле links целиком, у узла в move — только " +
			"изменённые поля места. Карту, начатую файлами, перед правкой переносит правка pull с отметкой загрузки. " +
			"Итог проверяет утилита слоя образа на снимке форка с картой и журналом правки. Подпись правки — имя учётной " +
			"записи. Повтор ключа request_id с тем же действием, адресом, полем и значением отдаёт записанную правку и " +
			"версию сразу после неё, а не журнала сейчас; с другим телом — 422 EXCHANGE_REQUEST_ID_REUSED. " +
			"expected_version — версия, которую видел кабинет: правку считают на той карте. Карту после неё меняли " +
			"в тех же местах (адрес тот же, поле то же или у одной из правок поля нет) — правка ложится столкновением: " +
			"state «столкновение», карта не меняется, версия растёт, у элементов current — что на карте сейчас, change " +
			"— правка, которая это место поставила; разбирает его decideMapChange. Места не пересеклись — обычная " +
			"правка. Отмену сверяют со всем журналом: она встаёт или отказывает, столкновением не ложится. " +
			"expected_version больше версии журнала — 409 EXCHANGE_VERSION_AHEAD.",
	})), h.editMap)

	huma.Register(api, decideMapErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "decideMapChange",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/maps/{map}/changes/{n}/decision",
		Tags:        []string{"maps"},
		Summary:     "Разбор столкновения или допущения агента человеком",
		Description: "Неразобранную правку n разбирает человек. Столкновение: confirm — пришедшее встаёт на место " +
			"действующего, before — что на карте сейчас, after — пришедшее; reject — остаётся действующее, элементы " +
			"разбора — элементы столкновения как есть. Допущение агента: confirm принимает его — карта меняется только " +
			"его удалениями элементов, до подтверждения они не действовали, элементы разбора — элементы допущения как " +
			"есть; reject возвращает элементы допущения к before — элементы разбора обратные, как у отмены; элементы, " +
			"изменённые после допущения переносом из файлов, — 409 EXCHANGE_ELEMENT_CHANGED. Разбор — одна правка " +
			"журнала confirm или reject с подписью учётной записи; у разобранной правки — статус «подтверждено» или " +
			"«отклонено» и разбор: номер, подпись и время. Итог, который меняет карту, проверяет утилита слоя, как " +
			"правку. Повтор ключа request_id с тем же решением отдаёт записанный разбор; правка уже разобрана другим " +
			"ключом — 409 EXCHANGE_CHANGE_DECIDED. Правки с номером n нет — 404 EXCHANGE_CHANGE_NOT_FOUND, у неё нет " +
			"статуса — 409 EXCHANGE_CHANGE_NOT_PENDING; агент не разбирает — 403 EXCHANGE_AGENT_CANNOT_DECIDE.",
	})), h.decideMapChange)

	huma.Register(api, overwriteMapErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "overwriteMapFiles",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/maps/{map}/overwrite",
		Tags:        []string{"maps"},
		Summary:     "Перезапись файлов карты из базы",
		Description: "Файлы карты изменили мимо кабинета или их нет, а человек решил оставить то, что в базе. mode " +
			"preview — показ: файлы папки карты по порядку с отпечатком диска и тем, что с каждым станет (replace — " +
			"содержимое заменится картой базы и пропадёт, create — файла нет, он появится, same — уже такой, keep — " +
			"кабинет его не пишет, он остаётся), replaced — файлы, чьё содержимое пропадёт. mode confirm — после «да» " +
			"человека: файлы базы пишутся тем же путём, что после правки, если диск тот, что в показе (seen_files — " +
			"files показа), иначе 409 EXCHANGE_OVERWRITE_PREVIEW_STALE — покажите снова. Правки файла правок, " +
			"которых нет в журнале базы, перезапись стёрла бы — 409 EXCHANGE_OVERWRITE_NOT_ALLOWED. Журнала " +
			"перезапись не пишет: прежнее содержимое файлов остаётся только в истории стратегии.",
	})), h.overwriteMapFiles)

	huma.Register(api, loadMapErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "loadMapFolder",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/maps/{map}/load",
		Tags:        []string{"maps"},
		Summary:     "Загрузка изменённых файлов карты",
		Description: "Файлы карты, которая уже в кабинете, изменили мимо него, а человек решил взять файлы. Файлы " +
			"проверяет утилита слоя. mode preview — показ: case — что можно сделать (unchanged — файлы те же, что в " +
			"кабинете; load — в файлах есть все правки кабинета и новые, new — их номера; overwrite — в кабинете есть " +
			"правки, которых нет в файлах, — только перезапись; load-or-overwrite — правки те же, а файлы нет, решает " +
			"человек; diverged — в каждом журнале есть правки, которых нет в другом, divergence — первая правка " +
			"кабинета и правки файлов после последней общей; missing — файла карты нет). Правку узнают по времени, " +
			"автору и действию, по порядку. losses — что пропадёт из кабинета, changed_inside — общие правки, " +
			"изменённые в файлах, transfer — перенос: чем файл карты отличается от карты по журналу файлов, он ляжет " +
			"в журнал правкой pull перед следующей правкой, stop — почему загрузить нельзя, хотя журналы позволяют. " +
			"mode confirm — после «да» человека: журнал и карта файлов ложатся в кабинет одной транзакцией, у папки — " +
			"новая отметка загрузки, если диск тот, что в показе (seen_files — files показа), иначе 409 " +
			"EXCHANGE_LOAD_PREVIEW_STALE. Загружают load и load-or-overwrite, unchanged ничего не меняет; overwrite и " +
			"missing — 409 EXCHANGE_LOAD_NOT_ALLOWED, diverged — 409 EXCHANGE_JOURNALS_DIVERGED, остановка — 409 " +
			"EXCHANGE_PENDING_ELEMENT_CHANGED или EXCHANGE_PENDING_ORDER_CHANGED.",
	})), h.loadMapFolder)

	huma.Register(api, listMapFilesErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "listMapFiles",
		Method:      http.MethodGet,
		Path:        "/api/projects/{id}/maps/{map}/files",
		Tags:        []string{"maps"},
		Summary:     "Файлы карты в стратегии",
		Description: "Дерево папки карты для экрана «Файлы»: группа map — файлы слоя и общего контекста в " +
			"docs/xpm/<карта>/, prep — подготовка встреч в ветке state. У файла — путь от корня форка, роль, кто " +
			"пишет (app — кабинет после каждой правки, app-build — map.md собирает утилита вместе с картой, agent — " +
			"агент, findings — кабинет после проверки и ответов на находки), размер и время изменения на диске и " +
			"состояние записи: written — такой, каким кабинет его записал " +
			"или загрузил, и база не впереди; behind — база впереди, файл ещё не записан; changed — изменён в обход " +
			"кабинета; missing — файла нет; outside — пишет не кабинет; unchecked — сверить не с чем; unreadable — файл " +
			"есть, но не прочесть текстом: ссылка, не обычный файл, сверх предела, нет прав или не UTF-8 (размера и " +
			"времени у такого файла нет, если он не прочитан). sync папки — по той же сверке с диском; files_write — " +
			"пишет ли приложение файлы карты на этом устройстве (open, closed, unavailable). Только чтение.",
	})), h.listMapFiles)

	huma.Register(api, getMapFileErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "getMapFile",
		Method:      http.MethodGet,
		Path:        "/api/projects/{id}/maps/{map}/files/{name}",
		Tags:        []string{"maps"},
		Summary:     "Файл карты текстом",
		Description: "Файл папки карты по имени из дерева listMapFiles: сведения, как в дереве, sha256 и содержимое " +
			"текстом UTF-8. Имени нет среди файлов папки или файла нет на диске — 404 EXCHANGE_FILE_NOT_FOUND; ссылка, " +
			"не обычный файл, файл сверх предела или не UTF-8 — 422 EXCHANGE_UNREADABLE_FILE. Только чтение.",
	})), h.getMapFile)

	huma.Register(api, listMapChangesErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "listMapChanges",
		Method:      http.MethodGet,
		Path:        "/api/projects/{id}/maps/{map}/changes",
		Tags:        []string{"maps"},
		Summary:     "Правки карты",
		Description: "Журнал правок карты в базе как есть, страницами: лист «Правки» — неразобранные " +
			"(state=допущение,столкновение) с давних, история элемента или карты — ref и order=desc. counts — по всему " +
			"журналу: pending — неразобранные, matched — правки под state и ref без учёта страницы. У разобранной правки — " +
			"decided: правка разбора, кто, когда и from — какой правка была до разбора; у правки разбора — decides, номера " +
			"разобранных ею. Только чтение.",
	})), h.listMapChanges)

	huma.Register(api, listMapCommentsErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "listMapComments",
		Method:      http.MethodGet,
		Path:        "/api/projects/{id}/maps/{map}/comments",
		Tags:        []string{"maps"},
		Summary:     "Комментарии карты",
		Description: "Ветки комментариев карты из базы: ref — ветки одного элемента (панель элемента), state — открытые " +
			"или решённые. Порядок — сначала открытые, потом решённые, внутри — по номеру; страниц нет. counts — по всей " +
			"карте без отбора: open — островок и раздел «Открытые», resolved — раздел «Решённые». У ветки — replies, число " +
			"ответов, и element_removed: элемента на карте нет, ветка остаётся, пока её не решат. Удалённых веток в ответе " +
			"нет. Только чтение.",
	})), h.listMapComments)

	huma.Register(api, postCommentErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "postComment",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/maps/{map}/comments",
		Tags:        []string{"maps"},
		Summary:     "Новая ветка комментариев",
		Description: "Ветка у элемента карты, карты целиком (xpm:map:<карта>) или подготовки (xpm:prep:<карта>); у линии " +
			"и барьера — у их точки. Элемент — на карте или в неразобранной правке агента, иначе 422 COMMENT_INVALID_POST; " +
			"field — поле первого уровня схемы вида. Номер — следующий в карте, удалённые номера не выдаются. Подпись — из " +
			"настроек кабинета, у сессии агента — «агент». Ворота — как у editMap по seen_load: только для чтения, вид " +
			"устарел, файлы изменились мимо кабинета — 409. Журнал правок и версия карты не меняются, на устойчивой карте " +
			"комментарии пишутся; файл map.comments.yaml догоняет базу после записи. Повтор request_id с тем же телом " +
			"отдаёт ту же ветку.",
	})), h.postComment)

	huma.Register(api, replyCommentErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "replyComment",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/maps/{map}/comments/{n}/posts",
		Tags:        []string{"maps"},
		Summary:     "Ответ в ветку комментариев",
		Description: "Запись в конец ветки n, и ветки элемента, которого на карте уже нет. Время записи не раньше " +
			"прошлой. Подпись, ворота и файл — как у postComment; повтор request_id с тем же телом отдаёт ту же ветку.",
	})), h.replyComment)

	huma.Register(api, setCommentStateErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "setCommentState",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/maps/{map}/comments/{n}/state",
		Tags:        []string{"maps"},
		Summary:     "Решить ветку или открыть снова",
		Description: "решён — у ветки отметка resolved: подпись и время записи; открыт — отметка снимается. Ветка уже в " +
			"этом состоянии — 409 COMMENT_ALREADY_RESOLVED или COMMENT_NOT_RESOLVED. Ворота и файл — как у postComment.",
	})), h.setCommentState)

	huma.Register(api, deleteCommentErrors.Declare(authgate.Secured(huma.Operation{
		OperationID:   "deleteComment",
		Method:        http.MethodDelete,
		Path:          "/api/projects/{id}/maps/{map}/comments/{n}",
		Tags:          []string{"maps"},
		DefaultStatus: http.StatusNoContent,
		Summary:       "Удалить ветку комментариев",
		Description: "Ветка уходит из листа и файла map.comments.yaml, её номер снова не выдаётся; вернуть — " +
			"restoreComment, пока карту не загрузили из файлов. Ветки нет или она уже удалена — 404 COMMENT_NOT_FOUND. " +
			"seen_load — в строке запроса. Подпись, ворота и файл — как у postComment.",
	})), h.deleteComment)

	huma.Register(api, restoreCommentErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "restoreComment",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/maps/{map}/comments/{n}/restore",
		Tags:        []string{"maps"},
		Summary:     "Вернуть удалённую ветку",
		Description: "Удалённая ветка возвращается с тем же номером и записями («Отменить» после удаления); не " +
			"удалённая — как есть. Карту после удаления загрузили из файлов — удалённых веток в базе нет: 409 " +
			"COMMENT_RESTORE_UNAVAILABLE. Подпись, ворота и файл — как у postComment.",
	})), h.restoreComment)
	huma.Register(api, listMapFindingsErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "listMapFindings",
		Method:      http.MethodGet,
		Path:        "/api/projects/{id}/maps/{map}/findings",
		Tags:        []string{"maps"},
		Summary:     "Находки карты",
		Description: "Находки смыслового аудита и решения по находкам проверки карты из базы, по порядку списка: " +
			"«открыта», «править», потом «принята» и «ложная»; внутри — ошибка, предупреждение, подсказка. open — " +
			"сколько ждут ответа, audits — последние прогоны аудита по лучам: пусто — аудит ещё не запускали. Фильтров " +
			"и страниц нет: панель элемента берёт находки своего ref из того же ответа. Только чтение.",
	})), h.listMapFindings)

	huma.Register(api, syncAuditFindingsErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "syncAuditFindings",
		Method:      http.MethodPut,
		Path:        "/api/projects/{id}/maps/{map}/findings/{audit}",
		Tags:        []string{"maps"},
		Summary:     "Прогон смыслового аудита по карте",
		Description: "Только агент с правами админа; переключатель правок агента прогон не останавливает: это не правка " +
			"карты. Прогон сливается с находками карты правилами помощника общей проверки (context.py merge) на снимке " +
			"форка с картой и находками из базы и трогает только находки своего аудита в своих границах — лучах lenses и " +
			"элементах refs: открытую и «править» по ключу code, ref, field обновляет — тексты, тяжесть, время, — новую " +
			"добавляет в конец «открытой», «принята» и «ложная» не поднимает, открытые и «править», которых прогон не " +
			"дал, убирает, решения — когда их элемента в карте нет. Ответ — ключи находок по спискам. Повтор того же " +
			"прогона ничего не меняет; изменил что-то — запись в карту: ворота записи, как у editMap, и файл " +
			"map.findings.yaml после неё тем же шагом, что после правки. Прогон, который помощник не сливает, или не по " +
			"форме — 422 FINDING_INVALID, причина — в логе сервиса.",
	})), h.syncAuditFindings)

	huma.Register(api, answerFindingErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "answerFinding",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/maps/{map}/findings/answer",
		Tags:        []string{"maps"},
		Summary:     "Ответ на находку карты",
		Description: "Ответ человека на находку по ключу code, ref, field: править — «Нужна правка», принята — «Так " +
			"задумано», ложная — «Находка ложная», обе — только с причиной why (иначе 422 FINDING_WHY_REQUIRED), " +
			"открыта — «Отменить»: ответ снимается, находка снова ждёт ответа. Подпись — строка подписи из настроек " +
			"кабинета (нет — 409 EXCHANGE_NO_SIGNATURE), у агента, который пишет ответ со слов человека, — «агент». " +
			"Ответ — находка, как в списке. Тот же ответ с той же причиной ничего не меняет; изменил — запись в карту: " +
			"ворота записи, как у editMap, и файл map.findings.yaml после неё. Находки нет — 404 FINDING_NOT_FOUND.",
	})), h.answerFinding)
}

func (h *Handler) listMapChanges(ctx context.Context, in *ExchangeMapChangesInput) (*ExchangeMapChangesOutput, error) {
	changes, err := h.uc.ListMapChanges(ctx, in.ID, in.Map, exchange.ChangeFilter{
		States: in.State, Ref: in.Ref, Desc: in.Order == "desc",
	}, in.Page)
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	out := &ExchangeMapChangesOutput{}
	out.Body.Data.FromChanges(in.Map, changes)
	out.Body.Page, out.Body.Size = in.Number, in.Size
	return out, nil
}

func (h *Handler) loadProject(ctx context.Context, in *ExchangeLoadInput) (*ExchangeLoadOutput, error) {
	report, err := h.uc.LoadProject(ctx, in.ID)
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	out := &ExchangeLoadOutput{}
	out.Body.Data.FromReport(report)
	return out, nil
}

func (h *Handler) listMaps(ctx context.Context, in *ExchangeMapsInput) (*ExchangeMapsOutput, error) {
	list, total, err := h.uc.ListMaps(ctx, in.ID, in.Page)
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	out := &ExchangeMapsOutput{}
	out.Body.Total, out.Body.Page, out.Body.Size = total, in.Number, in.Size
	out.Body.Data = make([]ExchangeMapCardView, len(list))
	for i, m := range list {
		out.Body.Data[i].FromCard(m)
	}
	return out, nil
}

func (h *Handler) overwriteMapFiles(ctx context.Context, in *ExchangeOverwriteMapInput) (*ExchangeOverwriteMapOutput, error) {
	seen := make([]exchange.Fingerprint, len(in.Body.SeenFiles))
	for i, f := range in.Body.SeenFiles {
		seen[i] = exchange.Fingerprint{Name: f.Name, SHA256: f.SHA256}
	}
	report, err := h.uc.OverwriteMapFiles(ctx, exchange.OverwriteMapFilesInput{
		ProjectID: in.ID, Slug: in.Map, Confirm: in.Body.Mode == "confirm", Seen: seen,
	})
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	out := &ExchangeOverwriteMapOutput{}
	out.Body.Data.FromReport(report)
	return out, nil
}

func (h *Handler) loadMapFolder(ctx context.Context, in *ExchangeLoadMapInput) (*ExchangeLoadMapOutput, error) {
	report, err := h.uc.LoadMapFolder(ctx, exchange.LoadMapFolderInput{
		ProjectID: in.ID, Slug: in.Map, Seen: fingerprints(in.Body.SeenFiles), Confirm: in.Body.Mode == "confirm",
	})
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	out := &ExchangeLoadMapOutput{}
	out.Body.Data.FromReport(report)
	return out, nil
}

func (h *Handler) listMapFiles(ctx context.Context, in *ExchangeMapInput) (*ExchangeMapFilesOutput, error) {
	view, err := h.uc.ListMapFiles(ctx, in.ID, in.Map)
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	out := &ExchangeMapFilesOutput{}
	out.Body.Data.FromView(view)
	return out, nil
}

func (h *Handler) getMapFile(ctx context.Context, in *ExchangeMapFileInput) (*ExchangeMapFileOutput, error) {
	file, err := h.uc.GetMapFile(ctx, in.ID, in.Map, in.Name)
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	out := &ExchangeMapFileOutput{}
	out.Body.Data.FromContent(file)
	return out, nil
}

func (h *Handler) editMap(ctx context.Context, in *ExchangeEditMapInput) (*ExchangeEditMapOutput, error) {
	edited, err := h.uc.EditMap(ctx, exchange.EditMapInput{
		ProjectID: in.ID, Slug: in.Map, Action: in.Body.Action, Ref: in.Body.Target.Ref, Field: in.Body.Target.Field,
		Value: in.Body.Value, Expected: in.Body.ExpectedVersion, Seen: in.Body.SeenLoad, RequestID: in.Body.RequestID,
	})
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	out := &ExchangeEditMapOutput{}
	out.Body.Data.FromOutput(edited)
	return out, nil
}

func (h *Handler) decideMapChange(ctx context.Context, in *ExchangeDecideMapChangeInput) (*ExchangeDecideMapChangeOutput, error) {
	decided, err := h.uc.DecideMapChange(ctx, exchange.DecideMapInput{
		ProjectID: in.ID, Slug: in.Map, N: in.N, Decision: in.Body.Decision, Seen: in.Body.SeenLoad,
		RequestID: in.Body.RequestID,
	})
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	out := &ExchangeDecideMapChangeOutput{}
	out.Body.Data.FromOutput(decided)
	return out, nil
}

func (h *Handler) getMap(ctx context.Context, in *ExchangeMapInput) (*ExchangeMapOutput, error) {
	view, err := h.uc.GetMap(ctx, in.ID, in.Map)
	if err != nil {
		return nil, exchangeErrors.Map(err)
	}
	out := &ExchangeMapOutput{}
	out.Body.Data.FromView(view)
	return out, nil
}

// Правило каждой ошибки домена — одно. exchangeErrors переводит в хендлерах их все (ни одна не уходит 500 — archtest),
// таблица операции объявляет в OpenAPI те, что отдаёт её usecase.
var (
	mapNotFoundRule    = httpkit.ErrorRule{Err: exchange.ErrMapNotFound, Status: http.StatusNotFound, Code: "EXCHANGE_MAP_NOT_FOUND", Detail: "Карты нет в базе проекта. Загрузите карты проекта из файлов форка."}
	notFoundRule       = httpkit.ErrorRule{Err: exchange.ErrNotFound, Status: http.StatusNotFound, Code: "EXCHANGE_PROJECT_NOT_FOUND", Detail: "Проект не найден. Проверьте, что он подключён на этом устройстве."}
	unavailableRule    = httpkit.ErrorRule{Err: exchange.ErrStrategyUnavailable, Status: http.StatusServiceUnavailable, Code: "EXCHANGE_STRATEGY_UNAVAILABLE", Detail: "Форк проекта не читается: папка проектов не задана, форк пропал или нет прав. Проверьте установку и подключите проект заново."}
	formatRule         = httpkit.ErrorRule{Err: exchange.ErrFormatVersionMismatch, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_FORMAT_VERSION_MISMATCH", Detail: "Формат слоя в стратегии новее, чем знает приложение, или изменён. Обновите приложение или верните схемы слоя из шаблона стратегии."}
	checkFailedRule    = httpkit.ErrorRule{Err: exchange.ErrLayerCheckFailed, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_LAYER_CHECK_FAILED", Detail: "Утилита слоя нашла в карте ошибки — карта в базу не попала. Проверьте карту скиллом слоя, исправьте ошибки и загрузите снова."}
	utilityFailedRule  = httpkit.ErrorRule{Err: exchange.ErrLayerUtilityFailed, Status: http.StatusBadGateway, Code: "EXCHANGE_LAYER_UTILITY_FAILED", Detail: "Утилита слоя не отработала. Повторите загрузку позже или проверьте образ приложения."}
	invalidFilesRule   = httpkit.ErrorRule{Err: exchange.ErrInvalidMapFiles, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_INVALID_MAP_FILES", Detail: "Файлы карты не по схемам слоя или не читаются — карта в базу не попала. Проверьте карту скиллом слоя."}
	fileNotFoundRule   = httpkit.ErrorRule{Err: exchange.ErrFileNotFound, Status: http.StatusNotFound, Code: "EXCHANGE_FILE_NOT_FOUND", Detail: "Такого файла у карты нет: имени нет среди файлов её папки или файла нет на диске. Обновите список файлов."}
	unreadableFileRule = httpkit.ErrorRule{Err: exchange.ErrUnreadableFile, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_UNREADABLE_FILE", Detail: "Файл карты не прочесть текстом: это ссылка, не обычный файл, файл больше предела или не в UTF-8. Замените его обычным текстовым файлом."}
	filesChangedRule   = httpkit.ErrorRule{Err: exchange.ErrFilesChanged, Status: http.StatusConflict, Code: "EXCHANGE_FILES_CHANGED", Detail: "Файлы карты менялись во время загрузки или её загрузил другой запрос. Повторите загрузку."}

	agentEditsRule       = httpkit.ErrorRule{Err: exchange.ErrAgentEditsDisabled, Status: http.StatusForbidden, Code: "EXCHANGE_AGENT_EDITS_DISABLED", Detail: "Правки карты от агента кабинет пока не принимает: разобрать их ещё негде. Передайте правку человеку — он внесёт её в кабинете."}
	requestReusedRule    = httpkit.ErrorRule{Err: exchange.ErrRequestReused, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_REQUEST_ID_REUSED", Detail: "Этот ключ запроса уже отдан другой правке. Передайте в request_id новый UUID и повторите правку.", Field: "body.request_id"}
	requestIDRule        = httpkit.ErrorRule{Err: exchange.ErrInvalidRequestID, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_INVALID_REQUEST_ID", Detail: "Ключ запроса — не UUID. Передайте в request_id новый UUID и повторите правку.", Field: "body.request_id"}
	noSignatureRule      = httpkit.ErrorRule{Err: exchange.ErrNoSignature, Status: http.StatusConflict, Code: "EXCHANGE_NO_SIGNATURE", Detail: "Правку нечем подписать: учётной записи нет. Войдите снова и повторите правку."}
	versionAheadRule     = httpkit.ErrorRule{Err: exchange.ErrVersionAhead, Status: http.StatusConflict, Code: "EXCHANGE_VERSION_AHEAD", Detail: "Версия карты в правке больше версии её журнала: такой карты не было. Обновите карту и повторите правку."}
	elementLockedRule    = httpkit.ErrorRule{Err: exchange.ErrElementLocked, Status: http.StatusConflict, Code: "EXCHANGE_ELEMENT_LOCKED", Detail: "Элемент — в неразобранной правке — столкновение или правка агента: его меняет только её разбор. Разберите её и повторите правку."}
	changeNotFoundRule   = httpkit.ErrorRule{Err: exchange.ErrChangeNotFound, Status: http.StatusNotFound, Code: "EXCHANGE_CHANGE_NOT_FOUND", Detail: "Правки с этим номером в журнале карты нет. Обновите карту и выберите столкновение среди неразобранных правок."}
	changeDecidedRule    = httpkit.ErrorRule{Err: exchange.ErrChangeDecided, Status: http.StatusConflict, Code: "EXCHANGE_CHANGE_DECIDED", Detail: "Столкновение уже разобрали. Обновите карту — разбор уже на ней."}
	changeNotPendingRule = httpkit.ErrorRule{Err: exchange.ErrChangeNotPending, Status: http.StatusConflict, Code: "EXCHANGE_CHANGE_NOT_PENDING", Detail: "Правка с этим номером — не столкновение и не допущение: разбирать в ней нечего. Обновите карту и выберите правку среди неразобранных."}
	agentDecideRule      = httpkit.ErrorRule{Err: exchange.ErrAgentCannotDecide, Status: http.StatusForbidden, Code: "EXCHANGE_AGENT_CANNOT_DECIDE", Detail: "Столкновения разбирает только человек. Передайте разбор человеку — он сделает его в кабинете."}
	readOnlyRule         = httpkit.ErrorRule{Err: exchange.ErrReadOnly, Status: http.StatusConflict, Code: "EXCHANGE_MAP_READ_ONLY", Detail: "Карта открыта только для чтения, правка в неё не записывается. Правьте карту, открытую для правки."}
	filesDivergedRule    = httpkit.ErrorRule{Err: exchange.ErrFilesDiverged, Status: http.StatusConflict, Code: "EXCHANGE_MAP_FILES_CHANGED", Detail: "Файлы карты изменились или пропали мимо кабинета. Загрузите карту из файлов или перезапишите файлы и повторите правку."}
	staleViewRule        = httpkit.ErrorRule{Err: exchange.ErrStaleView, Status: http.StatusConflict, Code: "EXCHANGE_MAP_VIEW_STALE", Detail: "Карту загрузили из файлов после того, как вы её открыли. Обновите карту и повторите правку."}
	invalidEditRule      = httpkit.ErrorRule{Err: exchange.ErrInvalidEdit, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_CHANGE_INVALID", Detail: "Правка не по виду действия: адрес не этой карты, поле id, вида узла или статуса карты, значение не той формы. Проверьте действие, адрес, поле и значение."}
	elementNotFoundRule  = httpkit.ErrorRule{Err: exchange.ErrElementNotFound, Status: http.StatusNotFound, Code: "EXCHANGE_ELEMENT_NOT_FOUND", Detail: "Элемента или поля правки в карте нет. Обновите карту и повторите правку."}
	idTakenRule          = httpkit.ErrorRule{Err: exchange.ErrIDTaken, Status: http.StatusConflict, Code: "EXCHANGE_ID_TAKEN", Detail: "Этот id уже есть в карте или был у удалённого элемента: id не переиспользуется. Выберите другой id."}
	nothingChangedRule   = httpkit.ErrorRule{Err: exchange.ErrNothingChanged, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_NOTHING_CHANGED", Detail: "Правка ничего не меняет: значение то же или поля и так нет. Измените значение или не отправляйте правку."}
	mapStableRule        = httpkit.ErrorRule{Err: exchange.ErrMapStable, Status: http.StatusConflict, Code: "EXCHANGE_MAP_STABLE", Detail: "Карта устойчивая, её не правят. Верните карту в работу и повторите правку."}
	editCheckFailedRule  = httpkit.ErrorRule{Err: exchange.ErrEditCheckFailed, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_EDIT_CHECK_FAILED", Detail: "Утилита слоя нашла бы в карте после правки ошибки — правка не записана. Проверьте правку по правилам слоя и повторите её."}
	invalidResultRule    = httpkit.ErrorRule{Err: exchange.ErrInvalidResult, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_INVALID_RESULT", Detail: "После правки карта была бы не по схеме слоя: поле или значение не той формы. Проверьте значение по схеме карты и повторите правку."}
	linkExistsRule       = httpkit.ErrorRule{Err: exchange.ErrLinkExists, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_LINK_EXISTS", Detail: "Между этими узлами линия уже есть: между парой узлов линия одна. Измените ту линию или соедините другие узлы."}
	elementChangedRule   = httpkit.ErrorRule{Err: exchange.ErrElementChanged, Status: http.StatusConflict, Code: "EXCHANGE_ELEMENT_CHANGED", Detail: "Элемент изменили после вашей правки: отмена затёрла бы это изменение. Поправьте элемент новой правкой."}
	undoRule             = httpkit.ErrorRule{Err: exchange.ErrUndoUnavailable, Status: http.StatusConflict, Code: "EXCHANGE_UNDO_UNAVAILABLE", Detail: "Отменить можно только свою последнюю правку на этой карте. Обновите карту и отмените её."}
	overwriteDeniedRule  = httpkit.ErrorRule{Err: exchange.ErrOverwriteNotAllowed, Status: http.StatusConflict, Code: "EXCHANGE_OVERWRITE_NOT_ALLOWED", Detail: "В файле правок карты есть правки, которых нет в кабинете: перезапись стёрла бы их. Загрузите карту из файлов и повторите."}
	previewStaleRule     = httpkit.ErrorRule{Err: exchange.ErrPreviewStale, Status: http.StatusConflict, Code: "EXCHANGE_OVERWRITE_PREVIEW_STALE", Detail: "Файлы карты изменились после показа перезаписи или показа не было. Покажите перезапись снова и подтвердите то, что увидели."}
	loadDeniedRule       = httpkit.ErrorRule{Err: exchange.ErrLoadNotAllowed, Status: http.StatusConflict, Code: "EXCHANGE_LOAD_NOT_ALLOWED", Detail: "В файлах карты нет правок, которые есть в кабинете, или нет самой карты: загрузка стёрла бы правки. Перезапишите файлы из кабинета."}
	divergedRule         = httpkit.ErrorRule{Err: exchange.ErrJournalDiverged, Status: http.StatusConflict, Code: "EXCHANGE_JOURNALS_DIVERGED", Detail: "И в кабинете, и в файлах есть правки, которых нет в другом журнале. Сведите журналы в стратегии и загрузите карту снова."}
	pendingElementRule   = httpkit.ErrorRule{Err: exchange.ErrPendingElementChanged, Status: http.StatusConflict, Code: "EXCHANGE_PENDING_ELEMENT_CHANGED", Detail: "В файлах мимо журнала изменён элемент неразобранной правки агента. Верните элемент в файлах или разберите правку и загрузите карту снова."}
	pendingOrderRule     = httpkit.ErrorRule{Err: exchange.ErrPendingOrderChanged, Status: http.StatusConflict, Code: "EXCHANGE_PENDING_ORDER_CHANGED", Detail: "В файлах мимо журнала переставлены дорожки, а неразобранная правка агента их тоже переставляет. Верните порядок в файлах или разберите правку и загрузите карту снова."}
	loadStaleRule        = httpkit.ErrorRule{Err: exchange.ErrLoadPreviewStale, Status: http.StatusConflict, Code: "EXCHANGE_LOAD_PREVIEW_STALE", Detail: "Файлы карты изменились после показа загрузки или показа не было. Покажите загрузку снова и подтвердите то, что увидели."}
	commentNotFoundRule  = httpkit.ErrorRule{Err: exchange.ErrCommentNotFound, Status: http.StatusNotFound, Code: "COMMENT_NOT_FOUND", Detail: "Ветки комментариев с таким номером в карте нет или её удалили. Обновите комментарии карты."}
	invalidPostRule      = httpkit.ErrorRule{Err: exchange.ErrInvalidPost, Status: http.StatusUnprocessableEntity, Code: "COMMENT_INVALID_POST", Detail: "Комментарий не записан: пустой текст, адрес не этой карты, элемента на карте нет или поле не из схемы его вида."}
	alreadyResolvedRule  = httpkit.ErrorRule{Err: exchange.ErrAlreadyResolved, Status: http.StatusConflict, Code: "COMMENT_ALREADY_RESOLVED", Detail: "Ветка уже решена. Обновите комментарии карты."}
	notResolvedRule      = httpkit.ErrorRule{Err: exchange.ErrNotResolved, Status: http.StatusConflict, Code: "COMMENT_NOT_RESOLVED", Detail: "Ветка уже открыта. Обновите комментарии карты."}
	restoreGoneRule      = httpkit.ErrorRule{Err: exchange.ErrRestoreUnavailable, Status: http.StatusConflict, Code: "COMMENT_RESTORE_UNAVAILABLE", Detail: "Ветку не вернуть: карту загрузили из файлов, удалённых веток в базе больше нет."}
	projectArchivedRule  = httpkit.ErrorRule{Err: exchange.ErrProjectArchived, Status: http.StatusConflict, Code: "EXCHANGE_PROJECT_ARCHIVED", Detail: "Проект в архиве, его только читают. Верните его из архива в списке проектов."}
	invalidMapRule       = httpkit.ErrorRule{Err: exchange.ErrInvalidMap, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_INVALID_MAP", Detail: "Карта не заведена: из названия не выходит адрес или паспорт не по схеме слоя. Назовите карту буквами или цифрами и проверьте поля паспорта.", Field: "body.name"}
	findingInvalidRule   = httpkit.ErrorRule{Err: exchange.ErrFindingInvalid, Status: http.StatusUnprocessableEntity, Code: "FINDING_INVALID", Detail: "Прогон аудита или ответ на находку не по форме: аудит, лучи, тяжесть, тексты, повтор ключа или предел. Исправьте прогон по схеме находок общего контекста и пришлите снова."}
	findingNotFoundRule  = httpkit.ErrorRule{Err: exchange.ErrFindingNotFound, Status: http.StatusNotFound, Code: "FINDING_NOT_FOUND", Detail: "Такой находки у карты нет. Обновите список находок и ответьте снова."}
	answerNotAllowedRule = httpkit.ErrorRule{Err: exchange.ErrFindingAnswerNotAllowed, Status: http.StatusConflict, Code: "FINDING_ANSWER_NOT_ALLOWED", Detail: "Эту находку ответом не закрывают: ошибку проверки исправляют в карте, а правило с признаком act закрывает действие. Исправьте карту или сделайте действие."}
	whyRequiredRule      = httpkit.ErrorRule{Err: exchange.ErrFindingWhyRequired, Status: http.StatusUnprocessableEntity, Code: "FINDING_WHY_REQUIRED", Detail: "Ответ «Так задумано» и «Находка ложная» — только с причиной. Напишите, почему, и ответьте снова.", Field: "body.why"}
	brokenReferenceRule  = httpkit.ErrorRule{Err: exchange.ErrBrokenReference, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_REFERENCE_BROKEN", Detail: "Правка рвёт ссылку внутри карты: на элемент ссылаются другие или новое ссылается на то, чего нет. Уберите ссылки и повторите правку."}

	exchangeErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, unavailableRule, formatRule, checkFailedRule, utilityFailedRule,
		invalidFilesRule, filesChangedRule, agentEditsRule, requestIDRule, requestReusedRule, noSignatureRule, versionAheadRule,
		elementLockedRule, changeNotFoundRule, changeDecidedRule, changeNotPendingRule, agentDecideRule,
		readOnlyRule, filesDivergedRule, staleViewRule, invalidEditRule, elementNotFoundRule, idTakenRule, nothingChangedRule,
		mapStableRule, editCheckFailedRule, invalidResultRule, brokenReferenceRule, linkExistsRule, elementChangedRule, undoRule,
		overwriteDeniedRule, previewStaleRule, loadDeniedRule, divergedRule, pendingElementRule, pendingOrderRule, loadStaleRule,
		fileNotFoundRule, unreadableFileRule, commentNotFoundRule, invalidPostRule, alreadyResolvedRule, notResolvedRule,
		restoreGoneRule, projectArchivedRule, invalidMapRule, findingInvalidRule, findingNotFoundRule, whyRequiredRule,
		answerNotAllowedRule, authgate.ForbiddenRule)

	createMapErrors = httpkit.NewErrorMap(notFoundRule, unavailableRule, formatRule, utilityFailedRule, invalidFilesRule,
		filesChangedRule, agentEditsRule, requestIDRule, requestReusedRule, noSignatureRule, editCheckFailedRule,
		projectArchivedRule, invalidMapRule, authgate.ForbiddenRule)
	listMapFindingsErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, unavailableRule, formatRule, utilityFailedRule,
		invalidFilesRule, authgate.ForbiddenRule)
	syncAuditFindingsErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, unavailableRule, formatRule, utilityFailedRule,
		invalidFilesRule, readOnlyRule, filesDivergedRule, staleViewRule, findingInvalidRule, projectArchivedRule,
		authgate.ForbiddenRule)
	answerFindingErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, unavailableRule, formatRule, utilityFailedRule,
		invalidFilesRule, noSignatureRule, readOnlyRule, filesDivergedRule, staleViewRule, findingInvalidRule,
		findingNotFoundRule, whyRequiredRule, answerNotAllowedRule, projectArchivedRule, authgate.ForbiddenRule)
	loadMapErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, unavailableRule, formatRule, checkFailedRule, utilityFailedRule,
		invalidFilesRule, filesChangedRule, noSignatureRule, loadDeniedRule, divergedRule, pendingElementRule, pendingOrderRule,
		loadStaleRule, projectArchivedRule, authgate.ForbiddenRule)
	overwriteMapErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, unavailableRule, formatRule, utilityFailedRule,
		invalidFilesRule, readOnlyRule, overwriteDeniedRule, previewStaleRule, projectArchivedRule, authgate.ForbiddenRule)
	loadProjectErrors = httpkit.NewErrorMap(notFoundRule, unavailableRule, formatRule, checkFailedRule, utilityFailedRule,
		invalidFilesRule, filesChangedRule, projectArchivedRule, authgate.ForbiddenRule)
	listMapFilesErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, unavailableRule, authgate.ForbiddenRule)
	getMapFileErrors   = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, unavailableRule, fileNotFoundRule, unreadableFileRule,
		authgate.ForbiddenRule)
	listMapChangesErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, invalidFilesRule, formatRule,
		authgate.ForbiddenRule)
	listMapCommentsErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, invalidFilesRule, formatRule,
		authgate.ForbiddenRule)
	postCommentErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, unavailableRule, formatRule, invalidFilesRule,
		requestIDRule, requestReusedRule, noSignatureRule, readOnlyRule, filesDivergedRule, staleViewRule, commentNotFoundRule,
		invalidPostRule, projectArchivedRule, authgate.ForbiddenRule)
	replyCommentErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, unavailableRule, formatRule, invalidFilesRule,
		requestIDRule, requestReusedRule, noSignatureRule, readOnlyRule, filesDivergedRule, staleViewRule, commentNotFoundRule,
		invalidPostRule, projectArchivedRule, authgate.ForbiddenRule)
	setCommentStateErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, unavailableRule, formatRule, invalidFilesRule,
		noSignatureRule, readOnlyRule, filesDivergedRule, staleViewRule, commentNotFoundRule, invalidPostRule,
		alreadyResolvedRule, notResolvedRule, projectArchivedRule, authgate.ForbiddenRule)
	deleteCommentErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, unavailableRule, formatRule, invalidFilesRule,
		noSignatureRule, readOnlyRule, filesDivergedRule, staleViewRule, commentNotFoundRule, invalidPostRule,
		projectArchivedRule, authgate.ForbiddenRule)
	restoreCommentErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, unavailableRule, formatRule, invalidFilesRule,
		noSignatureRule, readOnlyRule, filesDivergedRule, staleViewRule, restoreGoneRule, projectArchivedRule, authgate.ForbiddenRule)
	listMapsErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, authgate.ForbiddenRule)
	getMapErrors   = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, authgate.ForbiddenRule)
	editMapErrors  = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, unavailableRule, formatRule, utilityFailedRule,
		invalidFilesRule, agentEditsRule, requestIDRule, requestReusedRule, noSignatureRule, versionAheadRule, elementLockedRule,
		readOnlyRule,
		filesDivergedRule, staleViewRule, invalidEditRule, elementNotFoundRule, idTakenRule, nothingChangedRule, mapStableRule,
		editCheckFailedRule, invalidResultRule, brokenReferenceRule, linkExistsRule, elementChangedRule, undoRule,
		projectArchivedRule, authgate.ForbiddenRule)
	decideMapErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, unavailableRule, formatRule, utilityFailedRule,
		invalidFilesRule, agentDecideRule, requestIDRule, requestReusedRule, noSignatureRule, changeNotFoundRule,
		changeDecidedRule, changeNotPendingRule, elementLockedRule, readOnlyRule, filesDivergedRule, staleViewRule,
		invalidEditRule, elementNotFoundRule, mapStableRule, editCheckFailedRule, invalidResultRule, brokenReferenceRule,
		projectArchivedRule, authgate.ForbiddenRule)
)
