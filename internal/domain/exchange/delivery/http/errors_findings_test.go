// White-box (package http): таблицы ошибок неэкспортируемые.
package http

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

// OpenAPI операций находок объявляет ошибки, которые отдаёт их usecase (список — по коду usecase).
func TestErrorMaps_Findings(t *testing.T) {
	t.Parallel()
	forbidden := &policy.ForbiddenError{Reason: "test"}
	require.Empty(t, listMapFindingsErrors.Unmapped(exchange.ErrNotFound, exchange.ErrMapNotFound,
		exchange.ErrStrategyUnavailable, exchange.ErrFormatVersionMismatch, exchange.ErrLayerUtilityFailed,
		exchange.ErrInvalidMapFiles, forbidden))
	require.Empty(t, syncAuditFindingsErrors.Unmapped(exchange.ErrNotFound, exchange.ErrMapNotFound,
		exchange.ErrStrategyUnavailable, exchange.ErrFormatVersionMismatch, exchange.ErrLayerUtilityFailed,
		exchange.ErrInvalidMapFiles, exchange.ErrReadOnly, exchange.ErrFilesDiverged, exchange.ErrStaleView,
		exchange.ErrFindingInvalid, exchange.ErrProjectArchived, forbidden))
	require.Empty(t, answerFindingErrors.Unmapped(exchange.ErrNotFound, exchange.ErrMapNotFound, exchange.ErrStrategyUnavailable,
		exchange.ErrFormatVersionMismatch, exchange.ErrLayerUtilityFailed, exchange.ErrInvalidMapFiles, exchange.ErrNoSignature,
		exchange.ErrReadOnly, exchange.ErrFilesDiverged, exchange.ErrStaleView, exchange.ErrFindingInvalid,
		exchange.ErrFindingNotFound, exchange.ErrFindingWhyRequired, exchange.ErrFindingAnswerNotAllowed,
		exchange.ErrProjectArchived, forbidden))
}
