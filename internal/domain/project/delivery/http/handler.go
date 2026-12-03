package http

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/platform/authgate"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
	"git.stit.tech/stit-core/golibinfra/httpkit"
)

type Usecase interface {
	ConnectProject(ctx context.Context, in project.ConnectProjectInput) (*project.ProjectCard, error)
	ListProjects(ctx context.Context, org string, state project.State, page paging.Page) (*project.ProjectList, error)
	ChangeProjectState(ctx context.Context, id string, archived bool) (*project.ProjectCard, error)
}

type Handler struct {
	uc Usecase
}

func NewHandler(uc Usecase) *Handler { return &Handler{uc: uc} }

func Register(api huma.API, h *Handler) {
	huma.Register(api, connectProjectErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "connectProject",
		Method:      http.MethodPost,
		Path:        "/api/projects",
		Tags:        []string{"projects"},
		Summary:     "Подключить стратегию заказчика из папки проектов",
		Description: "Путь — к форку стратегии внутри папки проектов устройства. Тот же путь — проект как есть, " +
			"другой путь проекта той же организации — проект переносится на него. Описание — строка для перечня " +
			"проектов: новое заменяет прежнее, без него прежнее остаётся. Организацию встроенного проекта не " +
			"подключают. Ответ — карточка проекта, как в перечне.",
	})), h.connectProject)

	huma.Register(api, listProjectsErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "listProjects",
		Method:      http.MethodGet,
		Path:        "/api/projects",
		Tags:        []string{"projects"},
		Summary:     "Проекты устройства",
		Description: "Встроенные проекты — первыми, по порядку описи образа: stit-core с картой по умолчанию, за ним «Сеть клиник». За ними проекты по имени в порядке русского алфавита (ё — рядом с е, латиница — после кириллицы), при равных именах — по организации. У проекта — описание (у встроенного — из описи образа; нет — поля нет), maps — сколько карт в работе, pending — неразобранные правки агента по всем его картам, last_change.at — самая поздняя правка по картам (правок нет — поля нет). state — только проекты в работе (active) или в архиве (archived), без него — все; total — сколько проектов под отбором, counts — сколько всех проектов в работе и в архиве: вкладки перечня. Встроенные проекты всегда в работе.",
	})), h.listProjects)

	huma.Register(api, changeProjectStateErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "changeProjectState",
		Method:      http.MethodPost,
		Path:        "/api/projects/{id}/state",
		Tags:        []string{"projects"},
		Summary:     "Убрать проект в архив или вернуть в работу",
		Description: "Архив — только на этом устройстве: в файлы стратегии он не пишется, на другом устройстве проект " +
			"подключается в работе. Карты проекта в архиве только читают: запись в них — 409 EXCHANGE_PROJECT_ARCHIVED, " +
			"файлы карт догоняют базу, как и раньше. Проект уже в этом состоянии — та же карточка без записи. " +
			"Встроенный проект в архив не уходит — 409 PROJECT_BUILTIN. Ответ — карточка проекта, как в перечне.",
	})), h.changeProjectState)
}

func (h *Handler) connectProject(ctx context.Context, in *ProjectConnectInput) (*ProjectConnectOutput, error) {
	card, err := h.uc.ConnectProject(ctx, project.ConnectProjectInput{
		Org: in.Body.Org, Name: in.Body.Name, Strategy: in.Body.Strategy, Description: in.Body.Description,
	})
	if err != nil {
		return nil, projectErrors.Map(err)
	}
	out := &ProjectConnectOutput{}
	out.Body.Data.FromCard(card)
	return out, nil
}

func (h *Handler) listProjects(ctx context.Context, in *ProjectListInput) (*ProjectListOutput, error) {
	list, err := h.uc.ListProjects(ctx, in.Org, project.State(in.State), in.Page)
	if err != nil {
		return nil, projectErrors.Map(err)
	}
	out := &ProjectListOutput{}
	out.Body.Total = list.Total
	out.Body.Counts = ProjectCountsView{Active: list.Counts.Active, Archived: list.Counts.Archived}
	out.Body.Page = in.Number
	out.Body.Size = in.Size
	out.Body.Data = make([]ProjectView, len(list.Cards))
	for i := range list.Cards {
		out.Body.Data[i].FromCard(&list.Cards[i])
	}
	return out, nil
}

func (h *Handler) changeProjectState(ctx context.Context, in *ProjectStateInput) (*ProjectStateOutput, error) {
	card, err := h.uc.ChangeProjectState(ctx, in.ID, in.Body.State == string(project.StateArchived))
	if err != nil {
		return nil, projectErrors.Map(err)
	}
	out := &ProjectStateOutput{}
	out.Body.Data.FromCard(card)
	return out, nil
}

// Правило каждой ошибки домена — одно. projectErrors переводит в хендлерах их все (ни одна не уходит 500 — archtest),
// таблица операции объявляет в OpenAPI те, что отдаёт её usecase.
var (
	notFoundRule           = httpkit.ErrorRule{Err: project.ErrNotFound, Status: http.StatusNotFound, Code: "PROJECT_NOT_FOUND", Detail: "Проект не найден. Проверьте, что он подключён на этом устройстве."}
	invalidOrgRule         = httpkit.ErrorRule{Err: project.ErrInvalidOrg, Status: http.StatusUnprocessableEntity, Code: "PROJECT_INVALID_ORG", Detail: "Организация форка — строчные латинские буквы и цифры через дефис, до 64 знаков. Укажите организацию, как в адресе репозитория.", Field: "body.org"}
	invalidNameRule        = httpkit.ErrorRule{Err: project.ErrInvalidName, Status: http.StatusUnprocessableEntity, Code: "PROJECT_INVALID_NAME", Detail: "Имя заказчика пустое, длиннее 200 знаков или содержит недопустимый символ. Укажите имя от 1 до 200 знаков.", Field: "body.name"}
	invalidDescriptionRule = httpkit.ErrorRule{Err: project.ErrInvalidDescription, Status: http.StatusUnprocessableEntity, Code: "PROJECT_INVALID_DESCRIPTION", Detail: "Описание проекта длиннее 160 знаков или содержит недопустимый символ. Укажите описание до 160 знаков или не указывайте его.", Field: "body.description"}
	invalidStrategyRule    = httpkit.ErrorRule{Err: project.ErrInvalidStrategy, Status: http.StatusUnprocessableEntity, Code: "PROJECT_INVALID_STRATEGY", Detail: "Путь к форку — не абсолютный, с «..» или лишними разделителями, длиннее 1024 байт или с недопустимым символом. Укажите полный путь к папке форка.", Field: "body.strategy"}
	// Путь вне папки проектов и путь без форка — один ответ: по ответу не узнать, что лежит вне папки проектов.
	outsideRule         = httpkit.ErrorRule{Err: project.ErrOutsideProjects, Status: strategyMissingRule.Status, Code: strategyMissingRule.Code, Detail: strategyMissingRule.Detail, Field: strategyMissingRule.Field}
	strategyMissingRule = httpkit.ErrorRule{Err: project.ErrStrategyNotFound, Status: http.StatusUnprocessableEntity, Code: "PROJECT_STRATEGY_NOT_FOUND", Detail: "В папке проектов по этому пути нет форка стратегии: пути нет, он вне папки проектов или в папке нет схем слоя. Укажите полный путь к форку в папке проектов.", Field: "body.strategy"}
	formatRule          = httpkit.ErrorRule{Err: project.ErrFormatVersionMismatch, Status: http.StatusUnprocessableEntity, Code: "PROJECT_FORMAT_VERSION_MISMATCH", Detail: "Правила слоя в стратегии новее, чем знает приложение, или изменены. Обновите приложение или верните схемы слоя из шаблона стратегии."}
	unavailableRule     = httpkit.ErrorRule{Err: project.ErrStrategyUnavailable, Status: http.StatusServiceUnavailable, Code: "PROJECT_STRATEGY_UNAVAILABLE", Detail: "Папка проектов не задана или форк не читается. Проверьте установку и права на папку."}
	strategyTakenRule   = httpkit.ErrorRule{Err: project.ErrStrategyTaken, Status: http.StatusConflict, Code: "PROJECT_STRATEGY_TAKEN", Detail: "Этот форк уже подключён проектом другой организации. Проверьте путь или организацию."}
	invalidFolderRule   = httpkit.ErrorRule{Err: project.ErrInvalidMapFolder, Status: http.StatusUnprocessableEntity, Code: "PROJECT_INVALID_MAP_FOLDER", Detail: "Папка карты названа не по правилам слоя: строчные латинские буквы и цифры через дефис. Переименуйте папку карты."}
	unreadableFileRule  = httpkit.ErrorRule{Err: project.ErrUnreadableMapFile, Status: http.StatusUnprocessableEntity, Code: "PROJECT_UNREADABLE_MAP_FILE", Detail: "Файл карты — ссылка, не обычный файл или слишком большой. Замените его обычным файлом."}
	checkFailedRule     = httpkit.ErrorRule{Err: project.ErrLayerCheckFailed, Status: http.StatusUnprocessableEntity, Code: "PROJECT_LAYER_CHECK_FAILED", Detail: "Утилита слоя нашла в карте ошибки. Проверьте карту скиллом слоя и исправьте их."}
	utilityFailedRule   = httpkit.ErrorRule{Err: project.ErrLayerUtilityFailed, Status: http.StatusBadGateway, Code: "PROJECT_LAYER_UTILITY_FAILED", Detail: "Утилита слоя не отработала. Повторите позже или проверьте образ приложения."}
	concurrentRule      = httpkit.ErrorRule{Err: project.ErrConcurrentUpdate, Status: http.StatusConflict, Code: "PROJECT_CONCURRENT_UPDATE", Detail: "Проект в эту же минуту подключили или перенесли другим запросом. Повторите подключение."}
	readOnlyRule        = httpkit.ErrorRule{Err: project.ErrReadOnly, Status: http.StatusConflict, Code: "PROJECT_MAP_READ_ONLY", Detail: "Карта открыта только для чтения, правка в неё не записывается. Правьте карту, открытую для правки."}
	filesChangedRule    = httpkit.ErrorRule{Err: project.ErrFilesChanged, Status: http.StatusConflict, Code: "PROJECT_MAP_FILES_CHANGED", Detail: "Файлы карты изменились или пропали мимо кабинета. Загрузите карту из файлов или перезапишите файлы и повторите правку."}
	staleViewRule       = httpkit.ErrorRule{Err: project.ErrStaleView, Status: http.StatusConflict, Code: "PROJECT_MAP_VIEW_STALE", Detail: "Карту загрузили из файлов после того, как вы её открыли. Обновите карту и повторите правку."}
	builtinArchiveRule  = httpkit.ErrorRule{Err: project.ErrBuiltInArchive, Status: http.StatusConflict, Code: "PROJECT_BUILTIN", Detail: "Встроенный проект и его карты не архивируют: они приходят с приложением."}
	archivedRule        = httpkit.ErrorRule{Err: project.ErrProjectArchived, Status: http.StatusConflict, Code: "PROJECT_ARCHIVED", Detail: "Проект в архиве, его только читают. Верните его из архива в списке проектов."}
	mergeRefusedRule    = httpkit.ErrorRule{Err: project.ErrMergeRefused, Status: http.StatusUnprocessableEntity, Code: "PROJECT_FINDINGS_MERGE_REFUSED", Detail: "Помощник общей проверки не сливает прогон аудита с находками карты: прогон, его границы или файл находок не по схеме общего контекста. Исправьте прогон и пришлите снова."}
	builtinRule         = httpkit.ErrorRule{Err: project.ErrBuiltInProject, Status: http.StatusConflict, Code: "PROJECT_BUILTIN", Detail: "Эта организация — у встроенного проекта приложения: его не подключают и не переносят. Укажите организацию своего форка."}

	projectErrors = httpkit.NewErrorMap(notFoundRule, invalidOrgRule, invalidNameRule, invalidDescriptionRule, invalidStrategyRule, outsideRule,
		strategyMissingRule, formatRule, unavailableRule, strategyTakenRule, invalidFolderRule, unreadableFileRule,
		checkFailedRule, utilityFailedRule, mergeRefusedRule, concurrentRule, readOnlyRule, filesChangedRule, staleViewRule,
		builtinRule, builtinArchiveRule, archivedRule, authgate.ForbiddenRule)

	connectProjectErrors = httpkit.NewErrorMap(invalidOrgRule, invalidNameRule, invalidDescriptionRule, invalidStrategyRule, outsideRule,
		strategyMissingRule, formatRule, unavailableRule, strategyTakenRule, concurrentRule, builtinRule, authgate.ForbiddenRule)
	listProjectsErrors       = httpkit.NewErrorMap(authgate.ForbiddenRule)
	changeProjectStateErrors = httpkit.NewErrorMap(notFoundRule, builtinArchiveRule, concurrentRule, authgate.ForbiddenRule)
)
