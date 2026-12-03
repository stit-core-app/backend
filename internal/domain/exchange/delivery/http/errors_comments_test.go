// White-box (package http): таблицы ошибок неэкспортируемые.
package http

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

// OpenAPI комментариев карты объявляет ошибки, которые отдают ListMapComments и записи комментариев.
func TestCommentErrorMaps(t *testing.T) {
	t.Parallel()
	forbidden := &policy.ForbiddenError{Reason: "test"}
	require.Empty(t, listMapCommentsErrors.Unmapped(exchange.ErrNotFound, exchange.ErrMapNotFound, exchange.ErrInvalidMapFiles,
		exchange.ErrFormatVersionMismatch, forbidden))
	gate := []error{
		exchange.ErrNotFound, exchange.ErrMapNotFound, exchange.ErrStrategyUnavailable, exchange.ErrFormatVersionMismatch,
		exchange.ErrInvalidMapFiles, exchange.ErrNoSignature, exchange.ErrReadOnly, exchange.ErrFilesDiverged,
		exchange.ErrStaleView, exchange.ErrProjectArchived, forbidden,
	}
	write := append([]error{exchange.ErrCommentNotFound, exchange.ErrInvalidPost}, gate...)
	keyed := append([]error{exchange.ErrInvalidRequestID, exchange.ErrRequestReused}, write...)
	require.Empty(t, postCommentErrors.Unmapped(keyed...))
	require.Empty(t, replyCommentErrors.Unmapped(keyed...))
	require.Empty(t, setCommentStateErrors.Unmapped(append(write, exchange.ErrAlreadyResolved, exchange.ErrNotResolved)...))
	require.Empty(t, deleteCommentErrors.Unmapped(write...))
	require.Empty(t, restoreCommentErrors.Unmapped(append([]error{exchange.ErrRestoreUnavailable}, gate...)...))
}
