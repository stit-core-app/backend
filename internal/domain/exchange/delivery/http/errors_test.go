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
		exchange.ErrInvalidMapFiles, exchange.ErrFilesChanged, &policy.ForbiddenError{Reason: "test"}))
	require.Empty(t, listMapsErrors.Unmapped(exchange.ErrNotFound, &policy.ForbiddenError{Reason: "test"}))
	require.Empty(t, getMapErrors.Unmapped(exchange.ErrNotFound, exchange.ErrMapNotFound, &policy.ForbiddenError{Reason: "test"}))
}
