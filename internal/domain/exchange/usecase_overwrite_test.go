package exchange_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

var (
	baseSource  = []byte("xpm: 4\n# база\n")
	baseChanges = []byte("context: 1\n# база\n")
	agentChange = exchange.Change{N: 1, At: "2026-11-29T14:05:00+03:00", By: "агент", Action: "rename"}
)

// overwriteDisk — папка clinic на диске: файл слоя руками, файл правок — как в базе, комментариев нет.
func overwriteDisk() []exchange.DiskFile {
	return []exchange.DiskFile{
		{File: exchange.File{Name: "docs/xpm/clinic/map.yaml", Data: []byte("xpm: 4\n# руками\n")}, SHA256: "aa"},
		{File: exchange.File{Name: "docs/xpm/clinic/map.comments.yaml", Absent: true}},
		{File: exchange.File{Name: "docs/xpm/clinic/map.changes.yaml", Data: baseChanges}, SHA256: "cc"},
	}
}

// overwriteReads — ожидания показа: замок папки, карта и журнал базы, диск и сверка журналов — всё в транзакции.
func overwriteReads(m ucMocks, disk []exchange.DiskFile, base []exchange.Change) {
	lock := m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(false, nil).Once()
	m.mapRead.EXPECT().Map(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(&exchange.Map{Source: baseSource}, nil).Once().NotBefore(lock)
	m.changes.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(baseChanges, nil).Once().NotBefore(lock)
	m.posts.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(nil, nil).Once().NotBefore(lock)
	m.findings.EXPECT().Export(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(nil, nil).Once().NotBefore(lock)
	m.folders.EXPECT().Files(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(disk, nil).Once().NotBefore(lock)
	m.journal.EXPECT().FileJournal(mock.MatchedBy(pgkit.InTx), "p1", "clinic", baseChanges).
		Return(&exchange.FileJournal{Changes: []exchange.Change{agentChange}}, nil).Once()
	m.journal.EXPECT().Changes(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(base, nil).Once()
}

// Показ: файл слоя, изменённый руками, заменится — его содержимое пропадёт; файл правок уже такой; веток в базе нет —
// файл комментариев не пишут. Файлы не трогаются.
func TestOverwriteMapFiles_Preview(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	overwriteReads(m, overwriteDisk(), []exchange.Change{agentChange, {N: 2, At: "2026-12-02T10:00:00Z", By: "Аналитик", Action: "add"}})

	got, err := uc.OverwriteMapFiles(identitytest.Admin("a1"), exchange.OverwriteMapFilesInput{ProjectID: "p1", Slug: "clinic"})

	require.NoError(t, err)
	require.Equal(t, &exchange.OverwriteReport{Replaced: []string{"docs/xpm/clinic/map.yaml"}, Files: []exchange.OverwriteFile{
		{Fingerprint: exchange.Fingerprint{Name: "docs/xpm/clinic/map.yaml", SHA256: "aa"}, State: exchange.FileReplace},
		{Fingerprint: exchange.Fingerprint{Name: "docs/xpm/clinic/map.comments.yaml"}, State: exchange.FileKeep},
		{Fingerprint: exchange.Fingerprint{Name: "docs/xpm/clinic/map.changes.yaml", SHA256: "cc"}, State: exchange.FileSame},
	}}, got)
}

// Показ карты с ветками в базе: файл комментариев, изменённый руками, заменится ветками базы, а пропавший — появится.
func TestOverwriteMapFiles_PreviewComments(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		disk exchange.DiskFile
		want string
	}{
		{exchange.DiskFile{File: exchange.File{Name: "docs/xpm/clinic/map.comments.yaml", Data: []byte("# руками\n")}, SHA256: "bb"}, exchange.FileReplace},
		{exchange.DiskFile{File: exchange.File{Name: "docs/xpm/clinic/map.comments.yaml", Absent: true}}, exchange.FileCreate},
	} {
		uc, m := newUC(t)
		m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(true, nil).Once()
		m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(&exchange.Map{Source: baseSource}, nil).Once()
		m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
		m.posts.EXPECT().File(mock.Anything, "p1", "clinic").Return([]byte("comments: []\n"), nil).Once()
		m.findings.EXPECT().Export(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
		m.folders.EXPECT().Files(mock.Anything, "p1", "clinic").Return([]exchange.DiskFile{
			{File: exchange.File{Name: "docs/xpm/clinic/map.yaml", Data: baseSource}, SHA256: "aa"}, tc.disk,
		}, nil).Once()

		got, err := uc.OverwriteMapFiles(identitytest.Admin("a1"), exchange.OverwriteMapFilesInput{ProjectID: "p1", Slug: "clinic"})

		require.NoError(t, err)
		require.Equal(t, []string{exchange.FileSame, tc.want}, []string{got.Files[0].State, got.Files[1].State})
	}
}

// Показ карты без журнала в базе: файла правок нет — его и не пишут; файла слоя нет — он появится.
func TestOverwriteMapFiles_PreviewNoJournal(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(true, nil).Once()
	m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(&exchange.Map{Source: baseSource}, nil).Once()
	m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
	m.posts.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
	m.findings.EXPECT().Export(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
	m.folders.EXPECT().Files(mock.Anything, "p1", "clinic").Return([]exchange.DiskFile{
		{File: exchange.File{Name: "docs/xpm/clinic/map.yaml", Absent: true}},
		{File: exchange.File{Name: "docs/xpm/clinic/map.changes.yaml", Absent: true}},
	}, nil).Once()

	got, err := uc.OverwriteMapFiles(identitytest.Admin("a1"), exchange.OverwriteMapFilesInput{ProjectID: "p1", Slug: "clinic"})

	require.NoError(t, err)
	require.Equal(t, []string{exchange.FileCreate, exchange.FileKeep}, []string{got.Files[0].State, got.Files[1].State})
	require.Empty(t, got.Replaced)
}

// Подтверждение: файлы базы пишутся по отпечаткам показа и времени часов, в той же транзакции, что сверка.
func TestOverwriteMapFiles_Confirm(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	overwriteReads(m, overwriteDisk(), []exchange.Change{agentChange})
	seen := []exchange.Fingerprint{{Name: "docs/xpm/clinic/map.yaml", SHA256: "aa"}}
	m.folders.EXPECT().OverwriteFiles(mock.MatchedBy(pgkit.InTx), "p1", "clinic", exchange.MapExport{Source: baseSource, Changes: baseChanges}, seen, now).Return(nil).Once()

	got, err := uc.OverwriteMapFiles(identitytest.Admin("a1"), exchange.OverwriteMapFilesInput{
		ProjectID: "p1", Slug: "clinic", Confirm: true, Seen: seen,
	})

	require.NoError(t, err)
	require.True(t, got.Written)
	require.Equal(t, []string{"docs/xpm/clinic/map.yaml"}, got.Replaced)
}

// Отказы: без личности и не админу — 403; подтверждение без показа — ErrPreviewStale; в файле правок есть правки,
// которых нет в базе (лишняя, другой автор или действие), — ErrOverwriteNotAllowed; ошибки портов — как есть.
func TestOverwriteMapFiles_Refused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	in := exchange.OverwriteMapFilesInput{ProjectID: "p1", Slug: "clinic"}
	cases := []struct {
		name  string
		ctx   context.Context
		in    exchange.OverwriteMapFilesInput
		setup func(m ucMocks)
		want  error
	}{
		{"no identity", context.Background(), in, func(ucMocks) {}, &policy.ForbiddenError{}},
		{"client", identitytest.Client("c1"), in, func(ucMocks) {}, &policy.ForbiddenError{}},
		{"confirm without preview", identitytest.Admin("a1"), exchange.OverwriteMapFilesInput{ProjectID: "p1", Slug: "clinic", Confirm: true}, func(ucMocks) {}, exchange.ErrPreviewStale},
		{"base lacks the change", identitytest.Admin("a1"), in, func(m ucMocks) { overwriteReads(m, overwriteDisk(), []exchange.Change{}) }, exchange.ErrOverwriteNotAllowed},
		{"other author", identitytest.Admin("a1"), in, func(m ucMocks) {
			overwriteReads(m, overwriteDisk(), []exchange.Change{{N: 1, At: agentChange.At, By: "Аналитик", Action: agentChange.Action}})
		}, exchange.ErrOverwriteNotAllowed},
		{"other action", identitytest.Admin("a1"), in, func(m ucMocks) {
			overwriteReads(m, overwriteDisk(), []exchange.Change{{N: 1, At: agentChange.At, By: agentChange.By, Action: "add"}})
		}, exchange.ErrOverwriteNotAllowed},
		{"other time", identitytest.Admin("a1"), in, func(m ucMocks) {
			overwriteReads(m, overwriteDisk(), []exchange.Change{{N: 1, At: "2026-11-30T00:00:00Z", By: agentChange.By, Action: agentChange.Action}})
		}, exchange.ErrOverwriteNotAllowed},
		{"lock", identitytest.Admin("a1"), in, func(m ucMocks) {
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, exchange.ErrMapNotFound).Once()
		}, exchange.ErrMapNotFound},
		{"map", identitytest.Admin("a1"), in, func(m ucMocks) {
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		}, failure},
		{"journal file", identitytest.Admin("a1"), in, func(m ucMocks) {
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(&exchange.Map{Source: baseSource}, nil).Once()
			m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		}, failure},
		{"disk", identitytest.Admin("a1"), in, func(m ucMocks) {
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(&exchange.Map{Source: baseSource}, nil).Once()
			m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return(baseChanges, nil).Once()
			m.posts.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
			m.findings.EXPECT().Export(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
			m.folders.EXPECT().Files(mock.Anything, "p1", "clinic").Return(nil, exchange.ErrStrategyUnavailable).Once()
		}, exchange.ErrStrategyUnavailable},
		{"unreadable changes file", identitytest.Admin("a1"), in, func(m ucMocks) {
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(&exchange.Map{Source: baseSource}, nil).Once()
			m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return(baseChanges, nil).Once()
			m.posts.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
			m.findings.EXPECT().Export(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
			m.folders.EXPECT().Files(mock.Anything, "p1", "clinic").Return(overwriteDisk(), nil).Once()
			m.journal.EXPECT().FileJournal(mock.Anything, "p1", "clinic", baseChanges).Return(nil, exchange.ErrInvalidMapFiles).Once()
		}, exchange.ErrInvalidMapFiles},
		{"base journal", identitytest.Admin("a1"), in, func(m ucMocks) {
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(&exchange.Map{Source: baseSource}, nil).Once()
			m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return(baseChanges, nil).Once()
			m.posts.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
			m.findings.EXPECT().Export(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
			m.folders.EXPECT().Files(mock.Anything, "p1", "clinic").Return(overwriteDisk(), nil).Once()
			m.journal.EXPECT().FileJournal(mock.Anything, "p1", "clinic", baseChanges).
				Return(&exchange.FileJournal{Changes: []exchange.Change{agentChange}}, nil).Once()
			m.journal.EXPECT().Changes(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		}, failure},
		{"write", identitytest.Admin("a1"), exchange.OverwriteMapFilesInput{
			ProjectID: "p1", Slug: "clinic", Confirm: true, Seen: []exchange.Fingerprint{{Name: "docs/xpm/clinic/map.yaml"}},
		}, func(m ucMocks) {
			overwriteReads(m, overwriteDisk(), []exchange.Change{agentChange})
			m.folders.EXPECT().OverwriteFiles(mock.Anything, "p1", "clinic", exchange.MapExport{Source: baseSource, Changes: baseChanges}, mock.Anything, now).Return(exchange.ErrPreviewStale).Once()
		}, exchange.ErrPreviewStale},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			tc.setup(m)

			got, err := uc.OverwriteMapFiles(tc.ctx, tc.in)

			var forbidden *policy.ForbiddenError
			if errors.As(tc.want, &forbidden) {
				require.ErrorAs(t, err, &forbidden)
			} else {
				require.ErrorIs(t, err, tc.want)
			}
			require.Nil(t, got)
		})
	}
}
