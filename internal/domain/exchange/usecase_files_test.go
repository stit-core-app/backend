package exchange_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/logtest"
)

// Файлы карт, которые отстают от базы, догоняют её по одной, каждая — своей транзакцией под замком папки: карта и
// файлы правок и комментариев из базы, время записи — часов. Отказ карты — в лог, остальные карты пишутся; карта, чьи
// файлы изменили мимо приложения, — предупреждение в логе.
func TestWriteBehindMaps(t *testing.T) {
	t.Parallel()
	rec := logtest.Capture()
	uc, m := newLoggedUC(t, rec)
	failure := errors.New("disk full")
	m.folders.EXPECT().WithFindings(mock.Anything).Return([]exchange.FolderKey{}, nil).Once()
	m.folders.EXPECT().Behind(mock.Anything).Return([]exchange.FolderKey{
		{ProjectID: "p1", Slug: "atlas"}, {ProjectID: "p1", Slug: "clinic"}, {ProjectID: "p2", Slug: "zeta"},
	}, nil).Once()
	m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "atlas").Return(false, failure).Once()
	begin := m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(true, nil).Once()
	m.mapRead.EXPECT().Map(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(&exchange.Map{Source: edited}, nil).Once().NotBefore(begin)
	m.changes.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return([]byte("context: 1\n"), nil).Once().NotBefore(begin)
	m.posts.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return([]byte("comments: []\n"), nil).Once().NotBefore(begin)
	m.findings.EXPECT().Export(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(nil, nil).Once().NotBefore(begin)
	m.folders.EXPECT().WriteFiles(mock.MatchedBy(pgkit.InTx), "p1", "clinic", exchange.MapExport{
		Source: edited, Changes: []byte("context: 1\n"), Comments: []byte("comments: []\n"),
	}, now).Return(true, nil).Once()
	m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p2", "zeta").Return(true, nil).Once()
	m.mapRead.EXPECT().Map(mock.MatchedBy(pgkit.InTx), "p2", "zeta").Return(&exchange.Map{Source: []byte("xpm: 4\n")}, nil).Once()
	m.changes.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p2", "zeta").Return(nil, nil).Once()
	m.posts.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p2", "zeta").Return(nil, nil).Once()
	m.findings.EXPECT().Export(mock.MatchedBy(pgkit.InTx), "p2", "zeta").Return(nil, nil).Once()
	m.folders.EXPECT().WriteFiles(mock.MatchedBy(pgkit.InTx), "p2", "zeta", exchange.MapExport{Source: []byte("xpm: 4\n")}, now).Return(false, nil).Once()

	require.NoError(t, uc.WriteBehindMaps(context.Background()))

	failed, ok := rec.Find(slog.LevelWarn, "map files not written")
	require.True(t, ok)
	require.Equal(t, []string{"p1", "atlas"}, []string{failed.Str("project_id"), failed.Str("map")})
	written, ok := rec.Find(slog.LevelInfo, "map files written")
	require.True(t, ok)
	require.Equal(t, "clinic", written.Str("map"))
	diverged, ok := rec.Find(slog.LevelWarn, "map files changed outside the application: not written")
	require.True(t, ok)
	require.Equal(t, "zeta", diverged.Str("map"))
}

// Файлы, которые не отстают от базы, не пишутся и не читаются; отказ чтения карты или файла правок и отказ записи —
// в лог; отказ перечня папок — ошибка задачи.
func TestWriteBehindMaps_Fails(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	uc, m := newUC(t)
	m.folders.EXPECT().WithFindings(mock.Anything).Return(nil, failure).Once()
	require.ErrorIs(t, uc.WriteBehindMaps(context.Background()), failure)
	uc, m = newUC(t)
	m.folders.EXPECT().WithFindings(mock.Anything).Return([]exchange.FolderKey{}, nil).Once()
	m.folders.EXPECT().Behind(mock.Anything).Return(nil, failure).Once()
	require.ErrorIs(t, uc.WriteBehindMaps(context.Background()), failure)

	for name, arrange := range map[string]func(m ucMocks){
		"up to date": func(m ucMocks) {
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
		},
		"map": func(m ucMocks) {
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(true, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		},
		"changes file": func(m ucMocks) {
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(true, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(&exchange.Map{Source: edited}, nil).Once()
			m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		},
		"comments file": func(m ucMocks) {
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(true, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(&exchange.Map{Source: edited}, nil).Once()
			m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return([]byte("context: 1\n"), nil).Once()
			m.posts.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		},
		"findings file": func(m ucMocks) {
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(true, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(&exchange.Map{Source: edited}, nil).Once()
			m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return([]byte("context: 1\n"), nil).Once()
			m.posts.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
			m.findings.EXPECT().Export(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		},
		"write": func(m ucMocks) {
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(true, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(&exchange.Map{Source: edited}, nil).Once()
			m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return([]byte("context: 1\n"), nil).Once()
			m.posts.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
			m.findings.EXPECT().Export(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
			m.folders.EXPECT().WriteFiles(mock.Anything, "p1", "clinic", exchange.MapExport{Source: edited, Changes: []byte("context: 1\n")}, now).Return(false, failure).Once()
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rec := logtest.Capture()
			uc, m := newLoggedUC(t, rec)
			m.folders.EXPECT().WithFindings(mock.Anything).Return([]exchange.FolderKey{}, nil).Once()
			m.folders.EXPECT().Behind(mock.Anything).Return([]exchange.FolderKey{{ProjectID: "p1", Slug: "clinic"}}, nil).Once()
			arrange(m)

			require.NoError(t, uc.WriteBehindMaps(context.Background()))

			_, warned := rec.Find(slog.LevelWarn, "map files not written")
			require.Equal(t, name != "up to date", warned)
		})
	}
}
