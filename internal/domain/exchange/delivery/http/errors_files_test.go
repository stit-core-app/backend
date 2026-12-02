// White-box (package http): таблицы ошибок неэкспортируемые.
package http

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

// OpenAPI операций файлов карты объявляет ошибки, которые отдают ListMapFiles и GetMapFile.
func TestFileErrorMaps(t *testing.T) {
	t.Parallel()
	require.Empty(t, listMapFilesErrors.Unmapped(exchange.ErrNotFound, exchange.ErrMapNotFound, exchange.ErrStrategyUnavailable,
		exchange.ErrUnreadableFile, &policy.ForbiddenError{Reason: "test"}))
	require.Empty(t, getMapFileErrors.Unmapped(exchange.ErrNotFound, exchange.ErrMapNotFound, exchange.ErrStrategyUnavailable,
		exchange.ErrFileNotFound, exchange.ErrUnreadableFile, &policy.ForbiddenError{Reason: "test"}))
}
