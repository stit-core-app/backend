package module

import (
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/exchange/mocks"
	appconfig "git.stit.tech/stit-core-app/backend/internal/platform/config"
	"git.stit.tech/stit-core/golibinfra/logkit"
)

// Таймер файлов карт: период — из конфигурации, первый прогон — на старте сервиса, тело — находки из файлов и запись
// отставших карт.
func TestWriteFilesJob(t *testing.T) {
	t.Parallel()
	folders := mocks.NewMockFolders(t)
	folders.EXPECT().WithFindings(mock.Anything).Return([]exchange.FolderKey{}, nil).Once()
	folders.EXPECT().Behind(mock.Anything).Return([]exchange.FolderKey{}, nil).Once()
	uc := exchange.NewUsecase(exchange.UsecaseDeps{Folders: folders, Log: logkit.Nop()})

	job := newWriteFilesJob(uc, &appconfig.App{MapFilesCatchupInterval: 7 * time.Minute})

	require.Equal(t, []any{"exchange.map_files_catchup", 7 * time.Minute, true}, []any{job.Name, job.Interval, job.RunOnStart})
	require.NoError(t, job.Run(t.Context()))
}
