package journal_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core/golibinfra/pgkit"
)

// Правка, чьё место после версии автора меняли, ложится в журнал под замком столкновением: версия автора идёт в журнал
// как есть, файл правок дописывается.
func TestTrusted_Record_Collision(t *testing.T) {
	t.Parallel()
	tr, repo, codec := newTrusted(t)
	in := recordInput(3)
	in.Drafts = in.Drafts[1:]
	in.Drafts[0].Items = []journal.Item{{
		Ref: "xpm:point:clinic/1", Field: "name", Op: journal.OpChange, Before: json.RawMessage(`"а"`), After: json.RawMessage(`"б"`),
	}}
	want := journal.Change{
		N: 6, At: in.Drafts[0].At, By: "Аналитик", Action: "edit", State: journal.StateCollision, Refs: []string{"xpm:point:clinic/1"},
		Items: in.Drafts[0].Items,
	}
	repo.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(stored(t), nil).Once()
	repo.EXPECT().Request(mock.MatchedBy(pgkit.InTx), "j1", "r1").Return(0, "", journal.ErrNotFound).Once()
	codec.EXPECT().Append([]byte("context: 1\n"), "xpm:map:clinic", []journal.Change{want}).Return([]byte("appended"), nil).Once()
	repo.EXPECT().Append(mock.MatchedBy(pgkit.InTx), mock.Anything, []journal.Change{want}, "r1", "h1").Return(nil).Once()

	got, err := tr.Record(context.Background(), in)

	require.NoError(t, err)
	require.Equal(t, &journal.Recorded{Changes: []journal.Change{want}, Version: 6}, got, "the agent changed the name after version 3")
}

// Столкнётся ли правка — по журналу из базы, у правок без элементов — из файла правок.
func TestTrusted_Collides(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	name := []journal.Item{{Ref: "xpm:point:clinic/1", Field: "name", Op: journal.OpChange, Before: json.RawMessage(`"а"`), After: json.RawMessage(`"б"`)}}
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(stored(t), nil).Twice()

	stale, err := tr.Collides(context.Background(), "p1", "clinic", 3, name)
	require.NoError(t, err)
	require.True(t, stale, "the agent changed the name after version 3")
	fresh, err := tr.Collides(context.Background(), "p1", "clinic", 5, name)
	require.NoError(t, err)
	require.False(t, fresh)
}

// Журнал для правки с устаревшего вида: карта, какой её видел автор, — правки, действующие на его версии, и перенос той
// же загрузки после неё; элементы и версия — журнала сейчас.
func TestTrusted_Replay_View(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	first, pulled, later := rename("Прийти", "Прийти к врачу"), item("xpm:point:clinic/7", "", journal.OpAdd), rename("Прийти к врачу", "Прийти в клинику")
	loaded := item("xpm:point:clinic/6", "", journal.OpAdd)
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&journal.Journal{Slug: "clinic", Changes: []journal.Change{
		change(1, "агент", "pull", "", loaded),
		change(2, "Аналитик", "edit", "", first),
		change(3, "Аналитик", "reject", "", later),
		change(4, "агент", "pull", "", pulled),
		change(5, "Врач", "edit", "", later),
	}}, nil).Twice()

	got, err := tr.Replay(context.Background(), "p1", "clinic", "Аналитик", 2)

	require.NoError(t, err)
	require.Equal(t, []journal.Item{loaded, first, pulled}, got.View, "the pull after the view is of the load the author saw")
	require.Equal(t, []journal.Item{loaded, first, pulled, later}, got.Items)
	require.Equal(t, 5, got.Version)

	got, err = tr.Replay(context.Background(), "p1", "clinic", "Аналитик", -1)
	require.NoError(t, err)
	require.Nil(t, got.View, "no version of the view, no view")
}

// Разбор ложится под замком строки в транзакции: перенос — первым, правка разбора — в конец, у столкновения — статус и
// разбор в файле правок и в базе; ответ — записанные правки и версия.
func TestTrusted_Decide(t *testing.T) {
	t.Parallel()
	tr, repo, codec := newTrusted(t)
	in := decideInput(5)
	in.Drafts = append([]journal.Draft{recordInput(5).Drafts[0]}, in.Drafts...)
	pull := journal.Change{N: 6, At: in.Drafts[0].At, By: "агент", Action: "pull", Refs: []string{"xpm:point:clinic/7"}, Items: in.Drafts[0].Items}
	reject := journal.Change{N: 7, At: in.Drafts[1].At, By: "аналитик студии", Action: "reject", Refs: []string{"xpm:point:clinic/1"}, Items: in.Drafts[1].Items}
	collision := stored(t).Changes[4]
	collision.State, collision.Decided = journal.StateRejected, &journal.Decision{N: 7, By: "аналитик студии", At: in.Drafts[1].At}
	repo.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(stored(t), nil).Once()
	repo.EXPECT().Request(mock.MatchedBy(pgkit.InTx), "j1", "r1").Return(0, "", journal.ErrNotFound).Once()
	codec.EXPECT().Decide([]byte("context: 1\n"), "xpm:map:clinic", collision, []journal.Change{pull, reject}).Return([]byte("decided"), nil).Once()
	repo.EXPECT().Append(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(j *journal.Journal) bool {
		return string(j.Source) == "decided" && j.Version() == 7
	}), []journal.Change{pull, reject}, "r1", "h1").Return(nil).Once()
	repo.EXPECT().SetDecided(mock.MatchedBy(pgkit.InTx), "j1", collision).Return(nil).Once()

	got, err := tr.Decide(context.Background(), in)

	require.NoError(t, err)
	require.Equal(t, &journal.Recorded{Changes: []journal.Change{pull, reject}, Version: 7}, got)
}

// Повтор ключа разбора отдаёт записанную по нему правку и версию сразу после неё, без новой записи.
func TestTrusted_Decide_Replayed(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
	repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(3, "h1", nil).Once()

	got, err := tr.Decide(context.Background(), decideInput(2))

	require.NoError(t, err)
	require.Equal(t, &journal.Recorded{Changes: []journal.Change{stored(t).Changes[2]}, Version: 3, Replayed: true}, got)
}
