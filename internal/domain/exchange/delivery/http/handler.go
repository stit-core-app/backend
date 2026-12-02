package http

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/platform/authgate"
	"git.stit.tech/stit-core/golibinfra/httpkit"
)

type Usecase interface {
	LoadProject(ctx context.Context, projectID string) (*exchange.LoadReport, error)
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
			"или никак; карты в базе не меняются. Ошибка карты останавливает загрузку — повтор продолжит со следующей.",
	})), h.loadProject)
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

// Правило каждой ошибки домена — одно. exchangeErrors переводит в хендлерах их все (ни одна не уходит 500 — archtest),
// таблица операции объявляет в OpenAPI те, что отдаёт её usecase.
var (
	notFoundRule      = httpkit.ErrorRule{Err: exchange.ErrNotFound, Status: http.StatusNotFound, Code: "EXCHANGE_PROJECT_NOT_FOUND", Detail: "Проект не найден. Проверьте, что он подключён на этом устройстве."}
	unavailableRule   = httpkit.ErrorRule{Err: exchange.ErrStrategyUnavailable, Status: http.StatusServiceUnavailable, Code: "EXCHANGE_STRATEGY_UNAVAILABLE", Detail: "Форк проекта не читается: папка проектов не задана, форк пропал или нет прав. Проверьте установку и подключите проект заново."}
	formatRule        = httpkit.ErrorRule{Err: exchange.ErrFormatVersionMismatch, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_FORMAT_VERSION_MISMATCH", Detail: "Формат слоя в стратегии новее, чем знает приложение, или изменён. Обновите приложение или верните схемы слоя из шаблона стратегии."}
	checkFailedRule   = httpkit.ErrorRule{Err: exchange.ErrLayerCheckFailed, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_LAYER_CHECK_FAILED", Detail: "Утилита слоя нашла в карте ошибки — карта в базу не попала. Проверьте карту скиллом слоя, исправьте ошибки и загрузите снова."}
	utilityFailedRule = httpkit.ErrorRule{Err: exchange.ErrLayerUtilityFailed, Status: http.StatusBadGateway, Code: "EXCHANGE_LAYER_UTILITY_FAILED", Detail: "Утилита слоя не отработала. Повторите загрузку позже или проверьте образ приложения."}
	invalidFilesRule  = httpkit.ErrorRule{Err: exchange.ErrInvalidMapFiles, Status: http.StatusUnprocessableEntity, Code: "EXCHANGE_INVALID_MAP_FILES", Detail: "Файлы карты не по схемам слоя или не читаются — карта в базу не попала. Проверьте карту скиллом слоя."}
	filesChangedRule  = httpkit.ErrorRule{Err: exchange.ErrFilesChanged, Status: http.StatusConflict, Code: "EXCHANGE_FILES_CHANGED", Detail: "Файлы карты менялись во время загрузки или её загрузил другой запрос. Повторите загрузку."}

	exchangeErrors = httpkit.NewErrorMap(notFoundRule, unavailableRule, formatRule, checkFailedRule, utilityFailedRule,
		invalidFilesRule, filesChangedRule, authgate.ForbiddenRule)

	loadProjectErrors = httpkit.NewErrorMap(notFoundRule, unavailableRule, formatRule, checkFailedRule, utilityFailedRule,
		invalidFilesRule, filesChangedRule, authgate.ForbiddenRule)
)
