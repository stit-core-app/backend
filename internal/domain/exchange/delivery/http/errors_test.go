// White-box (package http): таблицы ошибок неэкспортируемые.
package http

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

// OpenAPI операции объявляет ошибки, которые отдаёт её usecase (список — по коду usecase). Что ни одна ошибка домена
// не уходит 500, держит таблица exchangeErrors и archtest TestDomainErrorTables.
func TestErrorMaps(t *testing.T) {
	t.Parallel()
	require.Empty(t, loadProjectErrors.Unmapped(exchange.ErrNotFound, exchange.ErrStrategyUnavailable,
		exchange.ErrFormatVersionMismatch, exchange.ErrLayerCheckFailed, exchange.ErrLayerUtilityFailed,
		exchange.ErrInvalidMapFiles, exchange.ErrFilesChanged, exchange.ErrProjectArchived, &policy.ForbiddenError{Reason: "test"}))
	require.Empty(t, listMapsErrors.Unmapped(exchange.ErrNotFound, &policy.ForbiddenError{Reason: "test"}))
	require.Empty(t, getMapErrors.Unmapped(exchange.ErrNotFound, exchange.ErrMapNotFound, &policy.ForbiddenError{Reason: "test"}))
	require.Empty(t, editMapErrors.Unmapped(exchange.ErrNotFound, exchange.ErrMapNotFound, exchange.ErrStrategyUnavailable,
		exchange.ErrFormatVersionMismatch, exchange.ErrLayerUtilityFailed, exchange.ErrInvalidMapFiles, exchange.ErrAgentEditsDisabled,
		exchange.ErrInvalidRequestID, exchange.ErrRequestReused, exchange.ErrNoSignature, exchange.ErrVersionAhead,
		exchange.ErrElementLocked, exchange.ErrReadOnly,
		exchange.ErrFilesDiverged, exchange.ErrStaleView, exchange.ErrInvalidEdit, exchange.ErrElementNotFound, exchange.ErrIDTaken,
		exchange.ErrNothingChanged, exchange.ErrMapStable, exchange.ErrEditCheckFailed, exchange.ErrInvalidResult,
		exchange.ErrBrokenReference, exchange.ErrLinkExists, exchange.ErrElementChanged, exchange.ErrUndoUnavailable,
		exchange.ErrProjectArchived, &policy.ForbiddenError{Reason: "test"}))
	require.Empty(t, decideMapErrors.Unmapped(exchange.ErrNotFound, exchange.ErrMapNotFound, exchange.ErrStrategyUnavailable,
		exchange.ErrFormatVersionMismatch, exchange.ErrLayerUtilityFailed, exchange.ErrInvalidMapFiles, exchange.ErrAgentCannotDecide,
		exchange.ErrInvalidRequestID, exchange.ErrRequestReused, exchange.ErrNoSignature, exchange.ErrChangeNotFound,
		exchange.ErrChangeDecided, exchange.ErrChangeNotPending, exchange.ErrElementLocked, exchange.ErrReadOnly,
		exchange.ErrFilesDiverged, exchange.ErrStaleView, exchange.ErrInvalidEdit, exchange.ErrElementNotFound,
		exchange.ErrMapStable, exchange.ErrEditCheckFailed, exchange.ErrInvalidResult, exchange.ErrBrokenReference,
		exchange.ErrProjectArchived, &policy.ForbiddenError{Reason: "test"}))
	require.Empty(t, overwriteMapErrors.Unmapped(exchange.ErrNotFound, exchange.ErrMapNotFound, exchange.ErrStrategyUnavailable,
		exchange.ErrFormatVersionMismatch, exchange.ErrLayerUtilityFailed, exchange.ErrInvalidMapFiles, exchange.ErrReadOnly,
		exchange.ErrOverwriteNotAllowed, exchange.ErrPreviewStale, exchange.ErrProjectArchived, &policy.ForbiddenError{Reason: "test"}))
	require.Empty(t, loadMapErrors.Unmapped(exchange.ErrNotFound, exchange.ErrMapNotFound, exchange.ErrStrategyUnavailable,
		exchange.ErrFormatVersionMismatch, exchange.ErrLayerCheckFailed, exchange.ErrLayerUtilityFailed, exchange.ErrInvalidMapFiles,
		exchange.ErrFilesChanged, exchange.ErrNoSignature, exchange.ErrLoadNotAllowed, exchange.ErrJournalDiverged,
		exchange.ErrPendingElementChanged, exchange.ErrPendingOrderChanged, exchange.ErrLoadPreviewStale,
		exchange.ErrProjectArchived, &policy.ForbiddenError{Reason: "test"}))
}
