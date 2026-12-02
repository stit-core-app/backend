package changesfile_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal/infra/changesfile"
)

// Любой файл либо разобран, либо отклонён ошибкой формата — без паники; разобранный — с правкой на каждую запись.
func FuzzParse(f *testing.F) {
	f.Add([]byte(base))
	f.Add([]byte("context: 1\nmap: xpm:map:clinic\nchanges: []\n"))
	f.Add([]byte("context: 2\n"))
	f.Add([]byte("- [\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		doc, err := changesfile.New().Parse(data)
		if err != nil {
			require.True(t, errors.Is(err, journal.ErrInvalidJournal) || errors.Is(err, journal.ErrFormatVersionMismatch), "%v", err)
			return
		}
		require.NotNil(t, doc.Changes)
		for _, c := range doc.Changes {
			require.NotEmpty(t, c.Refs, "change %d has items", c.N)
		}
	})
}
