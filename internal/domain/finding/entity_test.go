package finding_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/finding"
)

// Решение по машинной находке узнают по аудиту утилиты слоя; прогон аудита не поднимает только «принята» и «ложная».
func TestFinding_MachineAndSettled(t *testing.T) {
	t.Parallel()
	require.True(t, finding.Finding{Audit: finding.UtilityAudit}.Machine())
	require.False(t, finding.Finding{Audit: "xpm-audit"}.Machine())
	for state, settled := range map[string]bool{
		finding.StateOpen: false, finding.StateFix: false, finding.StateAccepted: true, finding.StateFalse: true,
	} {
		require.Equal(t, settled, finding.Finding{State: state}.Settled(), state)
	}
}
