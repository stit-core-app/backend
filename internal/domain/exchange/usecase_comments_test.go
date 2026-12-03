package exchange_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/logtest"
)

// Ветки карты — из базы по отбору как есть; ветка элемента, которого нет среди адресов карты и которого не держит
// неразобранная правка, отмечена; карта целиком и подготовка есть всегда.
func TestListMapComments(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	filter := exchange.CommentFilter{State: "открыт"}
	thread := func(n int, ref string) exchange.CommentThread {
		return exchange.CommentThread{N: n, Ref: ref, State: "открыт", Posts: []exchange.CommentPost{{By: "агент", At: "t", Text: "?"}}}
	}
	stored := &exchange.MapComments{Open: 5, Resolved: 1, Threads: []exchange.CommentThread{
		thread(1, "xpm:point:clinic/1"), thread(2, "xpm:point:clinic/9"), thread(3, "xpm:point:clinic/7"),
		thread(4, "xpm:map:clinic"), thread(5, "xpm:prep:clinic"),
	}}
	m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}, clinicFolder}, nil).Once()
	m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(&exchange.Journal{Locked: []string{"xpm:point:clinic/7"}}, nil).Once()
	m.mapRead.EXPECT().Refs(mock.Anything, "p1", "clinic").Return([]string{"xpm:point:clinic/1", "xpm:stage:clinic/a"}, nil).Once()
	m.threads.EXPECT().Comments(mock.Anything, "p1", "clinic", filter).Return(stored, nil).Once()

	got, err := uc.ListMapComments(identitytest.Admin("a1"), "p1", "clinic", filter)

	require.NoError(t, err)
	require.Equal(t, []int{5, 1}, []int{got.Open, got.Resolved})
	var removed []int
	for _, th := range got.Threads {
		if th.Removed {
			removed = append(removed, th.N)
		}
	}
	require.Equal(t, []int{2}, removed, "only the element that is not on the map and not under a pending change")
}

// Не админ — отказ до портов; нет проекта или карты, отказ журнала, карты или веток и сбой — ошибка как есть.
func TestListMapComments_Refused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	listed := func(m ucMocks) {
		m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{clinicFolder}, nil).Once()
	}
	journaled := func(m ucMocks) {
		listed(m)
		m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(&exchange.Journal{}, nil).Once()
	}
	tests := []struct {
		name    string
		ctx     context.Context
		arrange func(m ucMocks)
		want    error
	}{
		{"client", identitytest.Client("u1"), func(ucMocks) {}, &policy.ForbiddenError{}},
		{"no identity", context.Background(), func(ucMocks) {}, &policy.ForbiddenError{}},
		{"no project", identitytest.Admin("a1"), func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return(nil, exchange.ErrNotFound).Once()
		}, exchange.ErrNotFound},
		{"no map", identitytest.Admin("a1"), func(m ucMocks) {
			m.folders.EXPECT().List(mock.Anything, "p1").Return([]exchange.Folder{{Slug: "atlas"}}, nil).Once()
		}, exchange.ErrMapNotFound},
		{"journal", identitytest.Admin("a1"), func(m ucMocks) {
			listed(m)
			m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(nil, exchange.ErrMapNotFound).Once()
		}, exchange.ErrMapNotFound},
		{"map", identitytest.Admin("a1"), func(m ucMocks) {
			journaled(m)
			m.mapRead.EXPECT().Refs(mock.Anything, "p1", "clinic").Return(nil, exchange.ErrInvalidMapFiles).Once()
		}, exchange.ErrInvalidMapFiles},
		{"threads", identitytest.Admin("a1"), func(m ucMocks) {
			journaled(m)
			m.mapRead.EXPECT().Refs(mock.Anything, "p1", "clinic").Return([]string{}, nil).Once()
			m.threads.EXPECT().Comments(mock.Anything, "p1", "clinic", exchange.CommentFilter{}).Return(nil, failure).Once()
		}, failure},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			tc.arrange(m)

			got, err := uc.ListMapComments(tc.ctx, "p1", "clinic", exchange.CommentFilter{})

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

var (
	// postHash и replyHash — отпечатки тел новой ветки «Кто звонит?» у поля name точки 1 и ответа «Колл-центр» в ветку
	// 3: sha256 вида записи, адреса или номера, поля и текста в кавычках strconv.Quote.
	postHash  = "e3a53502cdd32c80b0117bc464bd7cb7c044399659d1a4217e9bd7ba5f9e0c95"
	replyHash = "228a764e59bc92edfd66389a9abdf42fa640c58b6f2b3fd75cc0a295c83bc08d"
	// commentsFile — файл комментариев карты из базы: его выгрузка сверяется с диском.
	commentsFile = []byte("context: 1\nmap: xpm:map:clinic\ncomments: []\n")
	postIn       = exchange.PostCommentInput{
		ProjectID: "p1", Slug: "clinic", Ref: "xpm:point:clinic/1", Field: "name", Text: "Кто звонит?", Seen: &seen,
		RequestID: requestID,
	}
	replyIn = exchange.ReplyCommentInput{ProjectID: "p1", Slug: "clinic", N: 3, Text: "Колл-центр", Seen: &seen, RequestID: requestID}
)

// commentThread — ветка n у адреса ref с одной записью.
func commentThread(n int, ref string) *exchange.CommentThread {
	return &exchange.CommentThread{N: n, Ref: ref, State: "открыт", Posts: []exchange.CommentPost{{By: "агент", At: "t", Text: "?"}}}
}

// arrangeCommentGate — ворота записи комментария в транзакции: замок папки, выгрузка базы с файлом комментариев,
// сверка вида и файлов, журнал с элементами неразобранных правок locked и адреса карты.
func arrangeCommentGate(m ucMocks, locked []string) {
	lock := m.folders.EXPECT().BeginFilesWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(false, nil).Once()
	m.mapRead.EXPECT().Map(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(&exchange.Map{Source: baseSource}, nil).Once().NotBefore(lock)
	m.changes.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(baseChanges, nil).Once().NotBefore(lock)
	m.posts.EXPECT().File(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(commentsFile, nil).Once().NotBefore(lock)
	m.findings.EXPECT().Export(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(nil, nil).Once().NotBefore(lock)
	m.folders.EXPECT().BeginWrite(mock.MatchedBy(pgkit.InTx), "p1", "clinic", &seen, exchange.MapExport{
		Source: baseSource, Changes: baseChanges, Comments: commentsFile,
	}).Return(nil, nil).Once()
	m.journal.EXPECT().Journal(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(&exchange.Journal{Locked: locked}, nil).Once()
	m.mapRead.EXPECT().Refs(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return([]string{"xpm:map:clinic", "xpm:point:clinic/1"}, nil).Once()
}

// arrangeCommentFiles — после записи файлы карты догоняют базу своей транзакцией, даже если клиент оборвал запрос.
func arrangeCommentFiles(m ucMocks) {
	alive := mock.MatchedBy(func(ctx context.Context) bool { return pgkit.InTx(ctx) && ctx.Err() == nil })
	m.folders.EXPECT().BeginFilesWrite(alive, "p1", "clinic").Return(false, nil).Once()
}

// Новая ветка человека: подпись — из настроек кабинета, время — часов; ворота правки, адрес — элемент карты, поле —
// из полей вида; ответ — ветка с отметкой, есть ли элемент на карте; в логе — номер ветки; файлы догоняют базу.
func TestPostComment(t *testing.T) {
	t.Parallel()
	rec := logtest.Capture()
	uc, m := newLoggedUC(t, rec)
	ctx, cancel := context.WithCancel(identitytest.Admin("a1"))
	m.posts.EXPECT().Recorded(ctx, "p1", "clinic", requestID, postHash).Return(nil, nil).Once()
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	arrangeCommentGate(m, nil)
	m.mapRead.EXPECT().Fields("point").Return([]string{"id", "name"}).Once()
	m.posts.EXPECT().Post(mock.MatchedBy(pgkit.InTx), exchange.CommentDraft{
		ProjectID: "p1", Slug: "clinic", Ref: "xpm:point:clinic/1", Field: "name", Text: "Кто звонит?", By: "Аналитик",
		At: "2026-01-01T12:00:00Z", RequestID: requestID, Hash: postHash,
	}).Return(commentThread(4, "xpm:point:clinic/1"), nil).Once().Run(func(mock.Arguments) { cancel() })
	arrangeCommentFiles(m)

	got, err := uc.PostComment(ctx, postIn)

	require.NoError(t, err)
	require.Equal(t, commentThread(4, "xpm:point:clinic/1"), got)
	entry, ok := rec.Find(slog.LevelInfo, "map comment written")
	require.True(t, ok)
	require.Equal(t, []any{"p1", "clinic"}, []any{entry.Str("project_id"), entry.Str("map")})
}

// Ветку начинают у карты целиком, у подготовки и у элемента неразобранной правки агента, поле подготовки не
// сверяется; у сессии агента подпись — «агент», имени она не читает.
func TestPostComment_Targets(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		ref, field string
		fields     []string
	}{
		{"xpm:map:clinic", "links", []string{"name", "links"}},
		{"xpm:prep:clinic", "questions", nil},
		{"xpm:point:clinic/9", "", nil},
	} {
		uc, m := newUC(t)
		in := postIn
		in.Ref, in.Field = tc.ref, tc.field
		m.posts.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, mock.Anything).Return(nil, nil).Once()
		arrangeCommentGate(m, []string{"xpm:point:clinic/9"})
		m.mapRead.EXPECT().Fields(mock.Anything).Return(tc.fields).Once()
		m.posts.EXPECT().Post(mock.Anything, mock.MatchedBy(func(d exchange.CommentDraft) bool {
			return d.Ref == tc.ref && d.Field == tc.field && d.By == "агент"
		})).Return(commentThread(1, tc.ref), nil).Once()
		arrangeCommentFiles(m)

		got, err := uc.PostComment(identitytest.With(identity.Identity{UserID: "a1", Role: identity.RoleAdmin, Agent: true}), in)

		require.NoError(t, err, tc.ref)
		require.False(t, got.Removed, tc.ref)
	}
}

// Адрес не этой карты, элемента нет на карте или поле не из полей вида — ErrInvalidPost до записи.
func TestPostComment_InvalidTarget(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ ref, field string }{
		{"xpm:point:atlas/1", ""}, {"xpm:point:clinic/7", ""}, {"xpm:point:clinic/1", "colour"},
	} {
		uc, m := newUC(t)
		in := postIn
		in.Ref, in.Field = tc.ref, tc.field
		m.posts.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, mock.Anything).Return(nil, nil).Once()
		m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
		arrangeCommentGate(m, nil)
		m.mapRead.EXPECT().Fields("point").Return([]string{"id", "name"}).Once()

		_, err := uc.PostComment(identitytest.Admin("a1"), in)

		require.ErrorIs(t, err, exchange.ErrInvalidPost, tc.ref)
	}
}

// Повтор ключа запроса с тем же телом до транзакции — записанная ветка с отметкой, есть ли её элемент на карте;
// ворота, подпись и запись не зовутся.
func TestPostComment_Replay(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.posts.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, postHash).Return(commentThread(2, "xpm:point:clinic/5"), nil).Once()
	m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(&exchange.Journal{}, nil).Once()
	m.mapRead.EXPECT().Refs(mock.Anything, "p1", "clinic").Return([]string{"xpm:point:clinic/1"}, nil).Once()

	got, err := uc.PostComment(identitytest.Admin("a1"), postIn)

	require.NoError(t, err)
	require.Equal(t, 2, got.N)
	require.True(t, got.Removed)
}

// Ответ в ветку и новое состояние — с подписью и временем, тем же путём ворот; ответ — в ветку элемента, которого на
// карте уже нет.
func TestReplyComment_SetCommentState(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	m.posts.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, replyHash).Return(nil, nil).Once()
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Twice()
	arrangeCommentGate(m, nil)
	m.posts.EXPECT().Reply(mock.MatchedBy(pgkit.InTx), exchange.CommentDraft{
		ProjectID: "p1", Slug: "clinic", N: 3, Text: "Колл-центр", By: "Аналитик", At: "2026-01-01T12:00:00Z",
		RequestID: requestID, Hash: replyHash,
	}).Return(commentThread(3, "xpm:point:clinic/5"), nil).Once()
	arrangeCommentFiles(m)

	replied, err := uc.ReplyComment(identitytest.Admin("a1"), replyIn)

	require.NoError(t, err)
	require.True(t, replied.Removed)

	arrangeCommentGate(m, nil)
	m.posts.EXPECT().SetState(mock.MatchedBy(pgkit.InTx), exchange.CommentDraft{
		ProjectID: "p1", Slug: "clinic", N: 3, State: "решён", By: "Аналитик", At: "2026-01-01T12:00:00Z",
	}).Return(commentThread(3, "xpm:point:clinic/1"), nil).Once()
	arrangeCommentFiles(m)

	resolved, err := uc.SetCommentState(identitytest.Admin("a1"), exchange.CommentStateInput{
		ProjectID: "p1", Slug: "clinic", N: 3, State: "решён", Seen: &seen,
	})

	require.NoError(t, err)
	require.False(t, resolved.Removed)
}

// Удаление и возврат ветки — с подписью и временем, тем же путём ворот; возврат отдаёт ветку с отметкой, есть ли её
// элемент на карте. Отказ записи — ошибка как есть, файлы не пишутся.
func TestDeleteComment_RestoreComment(t *testing.T) {
	t.Parallel()
	uc, m := newUC(t)
	ref := exchange.CommentRefInput{ProjectID: "p1", Slug: "clinic", N: 3, Seen: &seen}
	m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Times(4)
	arrangeCommentGate(m, nil)
	m.posts.EXPECT().Delete(mock.MatchedBy(pgkit.InTx), exchange.CommentDraft{
		ProjectID: "p1", Slug: "clinic", N: 3, By: "Аналитик", At: "2026-01-01T12:00:00Z",
	}).Return(commentThread(3, "xpm:point:clinic/1"), nil).Once()
	arrangeCommentFiles(m)

	require.NoError(t, uc.DeleteComment(identitytest.Admin("a1"), ref))

	arrangeCommentGate(m, nil)
	m.posts.EXPECT().Restore(mock.MatchedBy(pgkit.InTx), "p1", "clinic", 3).Return(commentThread(3, "xpm:point:clinic/5"), nil).Once()
	arrangeCommentFiles(m)

	restored, err := uc.RestoreComment(identitytest.Admin("a1"), ref)

	require.NoError(t, err)
	require.Equal(t, 3, restored.N)
	require.True(t, restored.Removed)

	arrangeCommentGate(m, nil)
	m.posts.EXPECT().Delete(mock.Anything, mock.Anything).Return(nil, exchange.ErrCommentNotFound).Once()
	require.ErrorIs(t, uc.DeleteComment(identitytest.Admin("a1"), ref), exchange.ErrCommentNotFound)
	arrangeCommentGate(m, nil)
	m.posts.EXPECT().Restore(mock.Anything, "p1", "clinic", 3).Return(nil, exchange.ErrRestoreUnavailable).Once()
	gone, err := uc.RestoreComment(identitytest.Admin("a1"), ref)
	require.ErrorIs(t, err, exchange.ErrRestoreUnavailable)
	require.Nil(t, gone)
}

// Отказы записи комментария: роль и ключ — до портов; повтор, подпись, ворота, журнал, адреса и запись — ошибка как
// есть, файлы не пишутся.
func TestCommentWrites_Refused(t *testing.T) {
	t.Parallel()
	failure := errors.New("db down")
	signed := func(m ucMocks) {
		m.posts.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, replyHash).Return(nil, nil).Once()
		m.signatures.EXPECT().Name(mock.Anything, "a1").Return("Аналитик", nil).Once()
	}
	locked := func(m ucMocks) {
		signed(m)
		m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, nil).Once()
	}
	exported := func(m ucMocks) {
		locked(m)
		m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(&exchange.Map{Source: baseSource}, nil).Once()
		m.changes.EXPECT().File(mock.Anything, "p1", "clinic").Return(baseChanges, nil).Once()
		m.posts.EXPECT().File(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
		m.findings.EXPECT().Export(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
	}
	opened := func(m ucMocks) {
		exported(m)
		m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, mock.Anything).Return(nil, nil).Once()
	}
	tests := []struct {
		name    string
		ctx     context.Context
		in      exchange.ReplyCommentInput
		arrange func(m ucMocks)
		want    error
	}{
		{"client", identitytest.Client("u1"), replyIn, func(ucMocks) {}, &policy.ForbiddenError{}},
		{"no identity", context.Background(), replyIn, func(ucMocks) {}, &policy.ForbiddenError{}},
		{
			"request id", identitytest.Admin("a1"),
			exchange.ReplyCommentInput{ProjectID: "p1", Slug: "clinic", N: 3, Text: "?"},
			func(ucMocks) {}, exchange.ErrInvalidRequestID,
		},
		{"replay", identitytest.Admin("a1"), replyIn, func(m ucMocks) {
			m.posts.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, replyHash).Return(nil, exchange.ErrRequestReused).Once()
		}, exchange.ErrRequestReused},
		{"replay journal", identitytest.Admin("a1"), replyIn, func(m ucMocks) {
			m.posts.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, replyHash).Return(commentThread(3, "xpm:map:clinic"), nil).Once()
			m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		}, failure},
		{"replay refs", identitytest.Admin("a1"), replyIn, func(m ucMocks) {
			m.posts.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, replyHash).Return(commentThread(3, "xpm:map:clinic"), nil).Once()
			m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(&exchange.Journal{}, nil).Once()
			m.mapRead.EXPECT().Refs(mock.Anything, "p1", "clinic").Return(nil, exchange.ErrInvalidMapFiles).Once()
		}, exchange.ErrInvalidMapFiles},
		{"signature", identitytest.Admin("a1"), replyIn, func(m ucMocks) {
			m.posts.EXPECT().Recorded(mock.Anything, "p1", "clinic", requestID, replyHash).Return(nil, nil).Once()
			m.signatures.EXPECT().Name(mock.Anything, "a1").Return("", exchange.ErrNoSignature).Once()
		}, exchange.ErrNoSignature},
		{"folder lock", identitytest.Admin("a1"), replyIn, func(m ucMocks) {
			signed(m)
			m.folders.EXPECT().BeginFilesWrite(mock.Anything, "p1", "clinic").Return(false, exchange.ErrMapNotFound).Once()
		}, exchange.ErrMapNotFound},
		{"export", identitytest.Admin("a1"), replyIn, func(m ucMocks) {
			locked(m)
			m.mapRead.EXPECT().Map(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		}, failure},
		{"gate", identitytest.Admin("a1"), replyIn, func(m ucMocks) {
			exported(m)
			m.folders.EXPECT().BeginWrite(mock.Anything, "p1", "clinic", &seen, mock.Anything).Return(nil, exchange.ErrReadOnly).Once()
		}, exchange.ErrReadOnly},
		{"journal", identitytest.Admin("a1"), replyIn, func(m ucMocks) {
			opened(m)
			m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		}, failure},
		{"refs", identitytest.Admin("a1"), replyIn, func(m ucMocks) {
			opened(m)
			m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(&exchange.Journal{}, nil).Once()
			m.mapRead.EXPECT().Refs(mock.Anything, "p1", "clinic").Return(nil, failure).Once()
		}, failure},
		{"write", identitytest.Admin("a1"), replyIn, func(m ucMocks) {
			opened(m)
			m.journal.EXPECT().Journal(mock.Anything, "p1", "clinic").Return(&exchange.Journal{}, nil).Once()
			m.mapRead.EXPECT().Refs(mock.Anything, "p1", "clinic").Return([]string{}, nil).Once()
			m.posts.EXPECT().Reply(mock.Anything, mock.Anything).Return(nil, exchange.ErrCommentNotFound).Once()
		}, exchange.ErrCommentNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uc, m := newUC(t)
			tc.arrange(m)

			got, err := uc.ReplyComment(tc.ctx, tc.in)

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
