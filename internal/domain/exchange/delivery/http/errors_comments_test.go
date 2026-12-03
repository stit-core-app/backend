// White-box (package http): таблицы ошибок неэкспортируемые.
package http

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

// OpenAPI комментариев карты объявляет ошибки, которые отдаёт ListMapComments.
func TestCommentErrorMaps(t *testing.T) {
	t.Parallel()
	require.Empty(t, listMapCommentsErrors.Unmapped(exchange.ErrNotFound, exchange.ErrMapNotFound, exchange.ErrInvalidMapFiles,
		exchange.ErrFormatVersionMismatch, &policy.ForbiddenError{Reason: "test"}))
}
