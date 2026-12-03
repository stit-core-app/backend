// White-box (package http): таблицы ошибок неэкспортируемые.
package http

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

// OpenAPI новой карты объявляет ошибки, которые отдаёт CreateMap.
func TestCreateMapErrorMaps(t *testing.T) {
	t.Parallel()
	require.Empty(t, createMapErrors.Unmapped(exchange.ErrNotFound, exchange.ErrStrategyUnavailable,
		exchange.ErrFormatVersionMismatch, exchange.ErrLayerUtilityFailed, exchange.ErrInvalidMapFiles, exchange.ErrFilesChanged,
		exchange.ErrAgentEditsDisabled, exchange.ErrInvalidRequestID, exchange.ErrRequestReused, exchange.ErrNoSignature,
		exchange.ErrEditCheckFailed, exchange.ErrProjectArchived, exchange.ErrInvalidMap, &policy.ForbiddenError{Reason: "test"}))
}
