package journal_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
)

// Время правки принято, только когда это RFC 3339 с поясом и настоящая дата; принятое хранится байт в байт.
func FuzzNewJournal(f *testing.F) {
	f.Add("2026-11-29T14:05:00+03:00")
	f.Add("2026-11-29T14:05:00.5Z")
	f.Add("2026-02-30T14:05:00Z")
	f.Add("2026-11-29 14:05:00+03:00")
	f.Add("")
	f.Fuzz(func(t *testing.T, at string) {
		doc := sample()
		doc.Changes[0].At = at
		j, err := journal.NewJournal("p1", "clinic", doc, nil)
		if err != nil {
			require.ErrorIs(t, err, journal.ErrInvalidJournal, "at %q", at)
			return
		}
		_, perr := time.Parse(time.RFC3339Nano, at)
		require.NoError(t, perr, "accepted at %q is RFC 3339", at)
		require.Equal(t, at, j.Changes[0].At)
	})
}
