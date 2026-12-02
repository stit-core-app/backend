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
	ListMaps(ctx context.Context, projectID string, page paging.Page) ([]exchange.MapSummary, int, error)
	GetMap(ctx context.Context, projectID, slug string) (*exchange.MapView, error)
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
			"загрузки; total — сколько карт всего.",
	})), h.listMaps)

	huma.Register(api, getMapErrors.Declare(authgate.Secured(huma.Operation{
		OperationID: "getMap",
		Method:      http.MethodGet,
		Path:        "/api/projects/{id}/maps/{map}",
		Tags:        []string{"maps"},
		Summary:     "Карта проекта целиком",
		Description: "Снимок файла map.yaml как есть, порядок списков, версия, неразобранные правки и занятые ими элементы.",
	})), h.getMap)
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
	out.Body.Data = make([]ExchangeMapSummaryView, len(list))
	for i, m := range list {
		out.Body.Data[i].FromSummary(m)
	}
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
	mapNotFoundRule   = httpkit.ErrorRule{Err: exchange.ErrMapNotFound, Status: http.StatusNotFound, Code: "EXCHANGE_MAP_NOT_FOUND", Detail: "Карты нет в базе проекта. Загрузите карты проекта из файлов форка."}
	notFoundRule      = httpkit.ErrorRule{Err: exchange.ErrNotFound, Status: http.StatusNotFound, Code: "EXCHANGE_PROJECT_NOT_FOUND", Detail: "Проект не найден. Проверьте, что он подключён на этом устройстве."}
	unavailableRule   = httpkit.ErrorRule{Err: exchange.ErrStrategyUnavailable, Status: http.StatusServiceUnavailable, Code: "EXCHANGE_STRATEGY_UNAVAILABLE", Detail: "Форк проекта не читается: папка проектов не задана, форк пропал или нет прав. Проверьте установку и подключите проект заново."}
	formatRule        = httpkit.ErrorRule{Err: exchange.ErrFormatVersionMismatch, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_FORMAT_VERSION_MISMATCH", Detail: "Формат слоя в стратегии новее, чем знает приложение, или изменён. Обновите приложение или верните схемы слоя из шаблона стратегии."}
	checkFailedRule   = httpkit.ErrorRule{Err: exchange.ErrLayerCheckFailed, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_LAYER_CHECK_FAILED", Detail: "Утилита слоя нашла в карте ошибки — карта в базу не попала. Проверьте карту скиллом слоя, исправьте ошибки и загрузите снова."}
	utilityFailedRule = httpkit.ErrorRule{Err: exchange.ErrLayerUtilityFailed, Status: http.StatusBadGateway, Code: "EXCHANGE_LAYER_UTILITY_FAILED", Detail: "Утилита слоя не отработала. Повторите загрузку позже или проверьте образ приложения."}
	invalidFilesRule  = httpkit.ErrorRule{Err: exchange.ErrInvalidMapFiles, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_INVALID_MAP_FILES", Detail: "Файлы карты не по схемам слоя или не читаются — карта в базу не попала. Проверьте карту скиллом слоя."}
	filesChangedRule  = httpkit.ErrorRule{Err: exchange.ErrFilesChanged, Status: http.StatusConflict, Code: "EXCHANGE_FILES_CHANGED", Detail: "Файлы карты менялись во время загрузки или её загрузил другой запрос. Повторите загрузку."}

	exchangeErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, unavailableRule, formatRule, checkFailedRule, utilityFailedRule,
		invalidFilesRule, filesChangedRule, authgate.ForbiddenRule)

	loadProjectErrors = httpkit.NewErrorMap(notFoundRule, unavailableRule, formatRule, checkFailedRule, utilityFailedRule,
		invalidFilesRule, filesChangedRule, authgate.ForbiddenRule)
	listMapsErrors = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, authgate.ForbiddenRule)
	getMapErrors   = httpkit.NewErrorMap(notFoundRule, mapNotFoundRule, authgate.ForbiddenRule)
)
