// White-box (package http): таблицы ошибок неэкспортируемые.
package http

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

// OpenAPI листа правок объявляет ошибки, которые отдаёт ListMapChanges.
func TestChangeErrorMaps(t *testing.T) {
	t.Parallel()
	require.Empty(t, listMapChangesErrors.Unmapped(exchange.ErrNotFound, exchange.ErrMapNotFound, exchange.ErrInvalidMapFiles,
		exchange.ErrFormatVersionMismatch, &policy.ForbiddenError{Reason: "test"}))
}
