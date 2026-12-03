package journal_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/journal"
	"git.stit.tech/stit-core-app/backend/internal/domain/journal/mocks"
	"git.stit.tech/stit-core/golibinfra/pgkit"
	"git.stit.tech/stit-core/golibinfra/testkit/pgtest"
)

// newTrusted — Trusted на строгих моках хранилища и разбора: вызов, которого тест не ждёт, — провал.
func newTrusted(t *testing.T) (*journal.Trusted, *mocks.MockJournalRepository, *mocks.MockJournalCodec) {
	t.Helper()
	repo, codec := mocks.NewMockJournalRepository(t), mocks.NewMockJournalCodec(t)
	return journal.NewTrusted(journal.TrustedDeps{Journals: repo, Codec: codec, Tx: pgtest.Identity{}}), repo, codec
}

// Журнал из файла разобран и проверен без базы: файл и правки как есть.
func TestTrusted_PrepareJournal(t *testing.T) {
	t.Parallel()
	tr, _, codec := newTrusted(t)
	source := []byte("context: 1\n")
	want, err := journal.NewJournal("p1", "clinic", sample(), source)
	require.NoError(t, err)
	codec.EXPECT().Parse(source).Return(sample(), nil).Once()

	got, err := tr.PrepareJournal(context.Background(), "p1", "clinic", source)

	require.NoError(t, err)
	require.Equal(t, want, got)
}

// Файла правок нет — журнал пуст, разбирать нечего.
func TestTrusted_PrepareJournal_NoFile(t *testing.T) {
	t.Parallel()
	tr, _, _ := newTrusted(t)

	got, err := tr.PrepareJournal(context.Background(), "p1", "clinic", nil)

	require.NoError(t, err)
	require.Equal(t, &journal.Journal{ProjectID: "p1", Slug: "clinic", Changes: []journal.Change{}}, got)
}

// Журнал ложится в базу в транзакции.
func TestTrusted_SaveJournal(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	j := &journal.Journal{ProjectID: "p1", Slug: "clinic", Changes: []journal.Change{}}
	repo.EXPECT().Save(mock.MatchedBy(pgkit.InTx), j).Return(nil).Once()

	require.NoError(t, tr.SaveJournal(context.Background(), j))
}

// Журнал карты — из хранилища как есть.
func TestTrusted_Journal(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	want := &journal.Journal{ID: "j1", ProjectID: "p1", Slug: "clinic"}
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(want, nil).Once()

	got, err := tr.Journal(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Same(t, want, got)
}

// На каждом исходе своих портов метод Trusted отдаёт ровно ошибки своей строки TrustedErrors и сбои инфраструктуры;
// каждая ошибка строки достижима.
func TestTrusted_ErrorsAreDeclared(t *testing.T) {
	t.Parallel()
	infra := errors.New("db down")
	other := sample()
	other.MapRef = "xpm:map:other"
	paths := []struct {
		method   string
		outcomes []error
		call     func(t *testing.T, outcome error) error
	}{
		{"PrepareJournal", []error{journal.ErrInvalidJournal, journal.ErrFormatVersionMismatch}, func(t *testing.T, outcome error) error {
			tr, _, codec := newTrusted(t)
			codec.EXPECT().Parse(mock.Anything).Return(journal.Document{}, outcome).Once()
			_, err := tr.PrepareJournal(context.Background(), "p1", "clinic", []byte{})
			return err
		}},
		{"PrepareJournal", []error{nil}, func(t *testing.T, _ error) error {
			tr, _, codec := newTrusted(t)
			codec.EXPECT().Parse(mock.Anything).Return(other, nil).Once()
			_, err := tr.PrepareJournal(context.Background(), "p1", "clinic", []byte{})
			return err
		}},
		{"SaveJournal", []error{infra, journal.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Save(mock.Anything, mock.Anything).Return(outcome).Once()
			return tr.SaveJournal(context.Background(), &journal.Journal{})
		}},
		{"DeleteJournal", []error{infra, journal.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Delete(mock.Anything, "p1", "clinic").Return(outcome).Once()
			return tr.DeleteJournal(context.Background(), "p1", "clinic")
		}},
		{"Heads", []error{infra, journal.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}, mock.Anything).Return(nil, outcome).Once()
			_, err := tr.Heads(context.Background(), "p1", []string{"clinic"})
			return err
		}},
		{"Journal", []error{infra, journal.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.Journal(context.Background(), "p1", "clinic")
			return err
		}},
		{"Journal", []error{journal.ErrInvalidJournal, journal.ErrFormatVersionMismatch}, func(t *testing.T, outcome error) error {
			tr, repo, codec := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(legacy(), nil).Once()
			codec.EXPECT().Parse(mock.Anything).Return(journal.Document{}, outcome).Once()
			_, err := tr.Journal(context.Background(), "p1", "clinic")
			return err
		}},
		{"Collides", []error{infra, journal.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.Collides(context.Background(), "p1", "clinic", 0, nil)
			return err
		}},
		{"Collides", []error{journal.ErrInvalidJournal, journal.ErrFormatVersionMismatch}, func(t *testing.T, outcome error) error {
			tr, repo, codec := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(legacy(), nil).Once()
			codec.EXPECT().Parse(mock.Anything).Return(journal.Document{}, outcome).Once()
			_, err := tr.Collides(context.Background(), "p1", "clinic", 0, nil)
			return err
		}},
		{"Decide", []error{infra, journal.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.Decide(context.Background(), decideInput(5))
			return err
		}},
		{"Decide", []error{journal.ErrInvalidChange}, func(t *testing.T, _ error) error {
			tr, _, _ := newTrusted(t)
			in := decideInput(5)
			in.Drafts = nil
			_, err := tr.Decide(context.Background(), in)
			return err
		}},
		{"Decide", []error{journal.ErrInvalidJournal, journal.ErrFormatVersionMismatch}, func(t *testing.T, outcome error) error {
			tr, repo, codec := newTrusted(t)
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(legacy(), nil).Once()
			codec.EXPECT().Parse(mock.Anything).Return(journal.Document{}, outcome).Once()
			_, err := tr.Decide(context.Background(), decideInput(5))
			return err
		}},
		{"Decide", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(0, "", outcome).Once()
			_, err := tr.Decide(context.Background(), decideInput(5))
			return err
		}},
		{"Decide", []error{journal.ErrRequestReused}, func(t *testing.T, _ error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(5, "h0", nil).Once()
			_, err := tr.Decide(context.Background(), decideInput(5))
			return err
		}},
		{"Decide", []error{journal.ErrLocked}, func(t *testing.T, _ error) error {
			tr, repo, _ := newTrusted(t)
			in := decideInput(5)
			in.Drafts = append([]journal.Draft{recordInput(5).Drafts[0]}, in.Drafts...)
			in.Drafts[0].Items[0].Ref = "xpm:point:clinic/1"
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(0, "", journal.ErrNotFound).Once()
			_, err := tr.Decide(context.Background(), in)
			return err
		}},
		{"Decide", []error{journal.ErrChangeNotFound, journal.ErrAlreadyDecided, journal.ErrNotPending}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			n := map[error]int{journal.ErrChangeNotFound: 9, journal.ErrAlreadyDecided: 2, journal.ErrNotPending: 1}[outcome]
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(0, "", journal.ErrNotFound).Once()
			_, err := tr.Decide(context.Background(), decideInput(n))
			return err
		}},
		{"Decide", []error{journal.ErrInvalidJournal, journal.ErrFormatVersionMismatch}, func(t *testing.T, outcome error) error {
			tr, repo, codec := newTrusted(t)
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(0, "", journal.ErrNotFound).Once()
			codec.EXPECT().Decide(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, outcome).Once()
			_, err := tr.Decide(context.Background(), decideInput(5))
			return err
		}},
		{"Decide", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, codec := newTrusted(t)
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(0, "", journal.ErrNotFound).Once()
			codec.EXPECT().Decide(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return([]byte("x"), nil).Once()
			repo.EXPECT().Append(mock.Anything, mock.Anything, mock.Anything, "r1", "h1").Return(outcome).Once()
			_, err := tr.Decide(context.Background(), decideInput(5))
			return err
		}},
		{"Decide", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, codec := newTrusted(t)
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(0, "", journal.ErrNotFound).Once()
			codec.EXPECT().Decide(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return([]byte("x"), nil).Once()
			repo.EXPECT().Append(mock.Anything, mock.Anything, mock.Anything, "r1", "h1").Return(nil).Once()
			repo.EXPECT().SetDecided(mock.Anything, "j1", mock.Anything).Return(outcome).Once()
			_, err := tr.Decide(context.Background(), decideInput(5))
			return err
		}},
		{"Record", []error{infra, journal.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.Record(context.Background(), recordInput(5))
			return err
		}},
		{"Record", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(0, "", outcome).Once()
			_, err := tr.Record(context.Background(), recordInput(5))
			return err
		}},
		{"Record", []error{journal.ErrRequestReused}, func(t *testing.T, _ error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(1, "h0", nil).Once()
			_, err := tr.Record(context.Background(), recordInput(5))
			return err
		}},
		{"Record", []error{journal.ErrInvalidChange}, func(t *testing.T, _ error) error {
			tr, _, _ := newTrusted(t)
			in := recordInput(5)
			in.Drafts = nil
			_, err := tr.Record(context.Background(), in)
			return err
		}},
		{"Record", []error{journal.ErrVersionAhead}, func(t *testing.T, _ error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(0, "", journal.ErrNotFound).Once()
			_, err := tr.Record(context.Background(), recordInput(6))
			return err
		}},
		{"Record", []error{journal.ErrInvalidJournal, journal.ErrFormatVersionMismatch}, func(t *testing.T, outcome error) error {
			tr, repo, codec := newTrusted(t)
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(legacy(), nil).Once()
			codec.EXPECT().Parse(mock.Anything).Return(journal.Document{}, outcome).Once()
			_, err := tr.Record(context.Background(), recordInput(5))
			return err
		}},
		{"Record", []error{journal.ErrLocked}, func(t *testing.T, _ error) error {
			tr, repo, _ := newTrusted(t)
			in := recordInput(5)
			in.Drafts[0].Items[0].Ref = "xpm:point:clinic/1"
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(0, "", journal.ErrNotFound).Once()
			_, err := tr.Record(context.Background(), in)
			return err
		}},
		{"Record", []error{journal.ErrInvalidJournal, journal.ErrFormatVersionMismatch}, func(t *testing.T, outcome error) error {
			tr, repo, codec := newTrusted(t)
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(0, "", journal.ErrNotFound).Once()
			codec.EXPECT().Append(mock.Anything, mock.Anything, mock.Anything).Return(nil, outcome).Once()
			_, err := tr.Record(context.Background(), recordInput(5))
			return err
		}},
		{"Record", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, codec := newTrusted(t)
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(0, "", journal.ErrNotFound).Once()
			codec.EXPECT().Append(mock.Anything, mock.Anything, mock.Anything).Return([]byte("x"), nil).Once()
			repo.EXPECT().Append(mock.Anything, mock.Anything, mock.Anything, "r1", "h1").Return(outcome).Once()
			_, err := tr.Record(context.Background(), recordInput(5))
			return err
		}},
		{"Record", []error{journal.ErrInvalidJournal, journal.ErrFormatVersionMismatch}, func(t *testing.T, outcome error) error {
			tr, repo, codec := newTrusted(t)
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(0, "", journal.ErrNotFound).Once()
			codec.EXPECT().Decide(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, outcome).Once()
			_, err := tr.Record(context.Background(), undoInput())
			return err
		}},
		{"Record", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, codec := newTrusted(t)
			repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(0, "", journal.ErrNotFound).Once()
			codec.EXPECT().Decide(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return([]byte("x"), nil).Once()
			repo.EXPECT().Append(mock.Anything, mock.Anything, mock.Anything, "r1", "h1").Return(nil).Once()
			repo.EXPECT().SetDecided(mock.Anything, "j1", mock.Anything).Return(outcome).Once()
			_, err := tr.Record(context.Background(), undoInput())
			return err
		}},
		{"Replay", []error{infra, journal.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.Replay(context.Background(), "p1", "clinic", "Аналитик", 0)
			return err
		}},
		{"Replay", []error{journal.ErrInvalidJournal, journal.ErrFormatVersionMismatch}, func(t *testing.T, outcome error) error {
			tr, repo, codec := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(legacy(), nil).Once()
			codec.EXPECT().Parse(mock.Anything).Return(journal.Document{}, outcome).Once()
			_, err := tr.Replay(context.Background(), "p1", "clinic", "Аналитик", 0)
			return err
		}},
		{"Replay", []error{journal.ErrInvalidJournal}, func(t *testing.T, _ error) error {
			tr, repo, codec := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(legacy(), nil).Once()
			codec.EXPECT().Parse(mock.Anything).Return(journal.Document{MapRef: "xpm:map:clinic"}, nil).Once()
			_, err := tr.Replay(context.Background(), "p1", "clinic", "Аналитик", 0)
			return err
		}},
		{"Recorded", []error{infra, journal.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.Recorded(context.Background(), "p1", "clinic", "r1", "h1")
			return err
		}},
		{"ListChanges", []error{infra, journal.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.ListChanges(context.Background(), "p1", "clinic", journal.Selection{})
			return err
		}},
		{"ListChanges", []error{journal.ErrInvalidJournal, journal.ErrFormatVersionMismatch}, func(t *testing.T, outcome error) error {
			tr, repo, codec := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(legacy(), nil).Once()
			codec.EXPECT().Parse(mock.Anything).Return(journal.Document{}, outcome).Once()
			_, err := tr.ListChanges(context.Background(), "p1", "clinic", journal.Selection{})
			return err
		}},
		{"Recorded", []error{infra, journal.ErrNotFound}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(0, "", outcome).Once()
			_, err := tr.Recorded(context.Background(), "p1", "clinic", "r1", "h1")
			return err
		}},
		{"Recorded", []error{journal.ErrRequestReused}, func(t *testing.T, _ error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(2, "h0", nil).Once()
			_, err := tr.Recorded(context.Background(), "p1", "clinic", "r1", "h1")
			return err
		}},
		{"Created", []error{infra}, func(t *testing.T, outcome error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().ProjectRequest(mock.Anything, "p1", "r1").Return("", 0, "", outcome).Once()
			_, err := tr.Created(context.Background(), "p1", "r1", "h1")
			return err
		}},
		{"Created", []error{journal.ErrRequestReused}, func(t *testing.T, _ error) error {
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().ProjectRequest(mock.Anything, "p1", "r1").Return("clinic", 1, "h0", nil).Once()
			_, err := tr.Created(context.Background(), "p1", "r1", "h1")
			return err
		}},
	}
	var methods []string
	for m := range reflect.TypeFor[*journal.Trusted]().Methods() {
		methods = append(methods, m.Name)
	}
	require.Equal(t, methods, slices.Sorted(maps.Keys(journal.TrustedErrors)), "every method of Trusted has its line in TrustedErrors")
	produced := map[string][]error{}
	for _, p := range paths {
		for _, outcome := range p.outcomes {
			err := p.call(t, outcome)
			require.Error(t, err)
			if errors.Is(err, infra) {
				continue
			}
			line := journal.TrustedErrors[p.method]
			i := slices.IndexFunc(line, func(e error) bool { return errors.Is(err, e) })
			require.NotEqual(t, -1, i, "%v is not in TrustedErrors[%s]", err, p.method)
			produced[p.method] = append(produced[p.method], line[i])
		}
	}
	for method, line := range journal.TrustedErrors {
		for _, listed := range line {
			require.Contains(t, produced[method], listed, "TrustedErrors[%s] lists %v, which the method never returns", method, listed)
		}
	}
}

// Журналы без правок — из хранилища как есть; неразобранные — допущения и столкновения, как у Journal.Pending.
func TestTrusted_Heads(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	want := map[string]journal.Head{"clinic": {Version: 4, At: "2026-11-29T15:10:00+03:00", By: "агент", Pending: 1}}
	repo.EXPECT().Heads(mock.Anything, "p1", []string{"clinic"}, []string{journal.StateAssumed, journal.StateCollision}).
		Return(want, nil).Once()

	got, err := tr.Heads(context.Background(), "p1", []string{"clinic"})

	require.NoError(t, err)
	require.Equal(t, want, got)
}

// stored — журнал карты clinic из базы: правки sample с элементами — поле name по каждому адресу, файл правок.
func stored(t *testing.T) *journal.Journal {
	t.Helper()
	doc := sample()
	for i, c := range doc.Changes {
		for _, ref := range c.Refs {
			doc.Changes[i].Items = append(doc.Changes[i].Items, journal.Item{
				Ref: ref, Field: "name", Op: journal.OpChange, Before: json.RawMessage(`"до"`), After: json.RawMessage(`"после"`),
			})
		}
	}
	j, err := journal.NewJournal("p1", "clinic", doc, []byte("context: 1\n"))
	require.NoError(t, err)
	j.ID = "j1"
	return j
}

// decideInput — reject столкновения n журнала stored по ключу r1.
func decideInput(n int) journal.DecideInput {
	return journal.DecideInput{ProjectID: "p1", Slug: "clinic", N: n, RequestID: "r1", Hash: "h1", Drafts: []journal.Draft{
		{At: "2026-12-02T12:00:00Z", By: "аналитик студии", Action: "reject", Items: []journal.Item{{
			Ref: "xpm:point:clinic/1", Field: "name", Op: journal.OpChange, Before: json.RawMessage(`"до"`), After: json.RawMessage(`"после"`),
		}}},
	}}
}

func recordInput(expected int) journal.RecordInput {
	return journal.RecordInput{ProjectID: "p1", Slug: "clinic", Expected: expected, RequestID: "r1", Hash: "h1", Drafts: []journal.Draft{
		{At: "2026-12-01T10:00:00Z", By: "агент", Action: "pull", Items: []journal.Item{{
			Ref: "xpm:point:clinic/7", Op: journal.OpAdd, After: json.RawMessage(`{"id":"7"}`),
		}}},
		{At: "2026-12-02T12:00:00Z", By: "Аналитик", Action: "edit", Items: []journal.Item{rename("Прийти", "Прийти к врачу")}},
	}}
}

// Правки ложатся в журнал под замком строки, в транзакции: номера — следом за версией, которую видел автор, файл правок —
// дозаписью; ключ запроса — у последней правки.
func TestTrusted_Record(t *testing.T) {
	t.Parallel()
	tr, repo, codec := newTrusted(t)
	in := recordInput(5)
	pull := journal.Change{N: 6, At: in.Drafts[0].At, By: "агент", Action: "pull", Refs: []string{"xpm:point:clinic/7"}, Items: in.Drafts[0].Items}
	edit := journal.Change{N: 7, At: in.Drafts[1].At, By: "Аналитик", Action: "edit", Refs: []string{"xpm:point:clinic/2"}, Items: in.Drafts[1].Items}
	repo.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(stored(t), nil).Once()
	repo.EXPECT().Request(mock.MatchedBy(pgkit.InTx), "j1", "r1").Return(0, "", journal.ErrNotFound).Once()
	codec.EXPECT().Append([]byte("context: 1\n"), "xpm:map:clinic", []journal.Change{pull, edit}).Return([]byte("appended"), nil).Once()
	repo.EXPECT().Append(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(j *journal.Journal) bool {
		return string(j.Source) == "appended" && j.Version() == 7
	}), []journal.Change{pull, edit}, "r1", "h1").Return(nil).Once()

	got, err := tr.Record(context.Background(), in)

	require.NoError(t, err)
	require.Equal(t, &journal.Recorded{Changes: []journal.Change{pull, edit}, Version: 7}, got)
}

// undoInput — отмена аналитиком студии своей последней правки журнала stored — confirm допущения агента 2.
func undoInput() journal.RecordInput {
	return journal.RecordInput{ProjectID: "p1", Slug: "clinic", Expected: 5, RequestID: "r1", Hash: "h1", Drafts: []journal.Draft{
		{At: "2026-12-02T12:00:00Z", By: "аналитик студии", Action: "undo", Items: []journal.Item{{
			Ref: "xpm:point:clinic/2", Field: "name", Op: journal.OpChange, Before: json.RawMessage(`"после"`), After: json.RawMessage(`"до"`),
		}}},
	}}
}

// Отмена своего разбора возвращает разобранную правку к прежнему статусу: в файле правок — с отменой в конце, в базе —
// статусом без разбора, в той же транзакции.
func TestTrusted_Record_Reopen(t *testing.T) {
	t.Parallel()
	tr, repo, codec := newTrusted(t)
	in := undoInput()
	undo := journal.Change{N: 6, At: in.Drafts[0].At, By: "аналитик студии", Action: "undo", Refs: []string{"xpm:point:clinic/2"}, Items: in.Drafts[0].Items}
	reopened := stored(t).Changes[1]
	reopened.State, reopened.Decided = journal.StateAssumed, nil
	repo.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(stored(t), nil).Once()
	repo.EXPECT().Request(mock.MatchedBy(pgkit.InTx), "j1", "r1").Return(0, "", journal.ErrNotFound).Once()
	codec.EXPECT().Decide([]byte("context: 1\n"), "xpm:map:clinic", reopened, []journal.Change{undo}).Return([]byte("reopened"), nil).Once()
	repo.EXPECT().Append(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(j *journal.Journal) bool {
		return string(j.Source) == "reopened" && j.Version() == 6 && j.Changes[1].State == journal.StateAssumed
	}), []journal.Change{undo}, "r1", "h1").Return(nil).Once()
	repo.EXPECT().SetDecided(mock.MatchedBy(pgkit.InTx), "j1", reopened).Return(nil).Once()

	got, err := tr.Record(context.Background(), in)

	require.NoError(t, err)
	require.Equal(t, &journal.Recorded{Changes: []journal.Change{undo}, Version: 6}, got)
}

// Повтор ключа запроса отдаёт записанную по нему правку и версию сразу после неё, без новой записи.
func TestTrusted_Record_Replayed(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	repo.EXPECT().GetForUpdate(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
	repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(1, "", nil).Once()

	got, err := tr.Record(context.Background(), recordInput(0))

	require.NoError(t, err)
	require.Equal(t, &journal.Recorded{Changes: []journal.Change{stored(t).Changes[0]}, Version: 1, Replayed: true}, got)
}

// Без ключа запроса повтора нет: ключ не ищется, правка ложится без него.
func TestTrusted_Record_NoRequestID(t *testing.T) {
	t.Parallel()
	tr, repo, codec := newTrusted(t)
	in := recordInput(5)
	in.RequestID, in.Drafts = "", in.Drafts[1:]
	edit := journal.Change{N: 6, At: in.Drafts[0].At, By: "Аналитик", Action: "edit", Refs: []string{"xpm:point:clinic/2"}, Items: in.Drafts[0].Items}
	repo.EXPECT().GetForUpdate(mock.MatchedBy(pgkit.InTx), "p1", "clinic").Return(stored(t), nil).Once()
	codec.EXPECT().Append([]byte("context: 1\n"), "xpm:map:clinic", []journal.Change{edit}).Return([]byte("appended"), nil).Once()
	repo.EXPECT().Append(mock.MatchedBy(pgkit.InTx), mock.MatchedBy(func(j *journal.Journal) bool {
		return string(j.Source) == "appended" && j.Version() == 6
	}), []journal.Change{edit}, "", "h1").Return(nil).Once()

	got, err := tr.Record(context.Background(), in)

	require.NoError(t, err)
	require.Equal(t, &journal.Recorded{Changes: []journal.Change{edit}, Version: 6}, got)
}

// Правка, записанная по ключу запроса, — без замка журнала, с версией сразу после неё, а не журнала сейчас.
func TestTrusted_Recorded(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
	repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(2, "", nil).Once()

	got, err := tr.Recorded(context.Background(), "p1", "clinic", "r1", "h1")

	require.NoError(t, err)
	require.Equal(t, &journal.Recorded{Changes: []journal.Change{stored(t).Changes[1]}, Version: 2, Replayed: true}, got)
}

// Ключ с тем же отпечатком тела — повтор; ключ, записанный без отпечатка, тело не сверяет; другой отпечаток — ключ отдан
// другой правке: ErrRequestReused.
func TestTrusted_Recorded_Hash(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, stored string
		want         error
	}{
		{"the same body", "h1", nil},
		{"a key without a hash", "", nil},
		{"another body", "h0", journal.ErrRequestReused},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tr, repo, _ := newTrusted(t)
			repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
			repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(2, tc.stored, nil).Once()

			got, err := tr.Recorded(context.Background(), "p1", "clinic", "r1", "h1")

			require.ErrorIs(t, err, tc.want)
			require.Equal(t, tc.want == nil, got != nil)
		})
	}
}

// Ключ, записанный другим запросом между чтением журнала и ключа, указывает на правку, которой в прочитанном журнале
// ещё нет: «нет такого» — её отдаст повтор под замком, а не паника.
func TestTrusted_Recorded_AfterTheRead(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(stored(t), nil).Once()
	repo.EXPECT().Request(mock.Anything, "j1", "r1").Return(len(stored(t).Changes)+1, "", nil).Once()

	got, err := tr.Recorded(context.Background(), "p1", "clinic", "r1", "h1")

	require.ErrorIs(t, err, journal.ErrNotFound)
	require.Nil(t, got)
}

// legacy — журнал из базы, где у первой правки нет элементов: они только в файле правок.
func legacy() *journal.Journal {
	return &journal.Journal{Slug: "clinic", Source: []byte("context: 1\n"), Changes: []journal.Change{
		{N: 1, At: "2026-12-01T10:00:00Z", By: "агент", Action: "pull", Refs: []string{"xpm:point:clinic/2"}},
		{
			N: 2, At: "2026-12-02T10:00:00Z", By: "Аналитик", Action: "edit", Refs: []string{"xpm:point:clinic/2", "xpm:point:clinic/3"},
			Items: []journal.Item{rename("Прийти к врачу", "Прийти в клинику")},
		},
	}}
}

// Журнал для правки карты: элементы действующих правок по порядку, у правки из базы без элементов — из файла правок,
// адреса всех элементов журнала и последняя правка автора.
func TestTrusted_Replay(t *testing.T) {
	t.Parallel()
	tr, repo, codec := newTrusted(t)
	fromFile := []journal.Item{rename("Прийти", "Прийти к врачу")}
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(legacy(), nil).Once()
	codec.EXPECT().Parse([]byte("context: 1\n")).Return(journal.Document{MapRef: "xpm:map:clinic", Changes: []journal.Change{
		{N: 1, Items: fromFile}, {N: 2, Items: []journal.Item{rename("не", "из базы")}},
	}}, nil).Once()

	got, err := tr.Replay(context.Background(), "p1", "clinic", "Аналитик", 2)

	require.NoError(t, err)
	require.Equal(t, &journal.Replay{
		Items:   []journal.Item{fromFile[0], rename("Прийти к врачу", "Прийти в клинику")},
		Refs:    []string{"xpm:point:clinic/2", "xpm:point:clinic/3"},
		Own:     &legacy().Changes[1],
		Version: 2,
	}, got)
}

// Своя последняя правка — разбор: журнал отдаёт и действующие правки после его отмены — допущение агента снова
// неразобранное, confirm карту не ведёт.
func TestTrusted_Replay_OwnDecision(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	j := stored(t)
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(j, nil).Once()

	got, err := tr.Replay(context.Background(), "p1", "clinic", "аналитик студии", 5)

	require.NoError(t, err)
	require.Equal(t, &j.Changes[2], got.Own)
	require.Equal(t, []journal.Item{j.Changes[0].Items[0], j.Changes[1].Items[0], j.Changes[1].Items[1], j.Changes[3].Items[0]},
		got.Restore)
	require.Equal(t, got.Items, got.Restore, "the confirm of an assumption without removals and claims changed nothing")
}

// Своя правка из базы без элементов берёт их из файла правок: отмена обращает то, что правка сделала.
func TestTrusted_Replay_OwnFromFile(t *testing.T) {
	t.Parallel()
	tr, repo, codec := newTrusted(t)
	fromFile := []journal.Item{rename("Прийти", "Прийти к врачу")}
	own := journal.Change{N: 1, At: "2026-12-01T10:00:00Z", By: "Аналитик", Action: "edit", Refs: []string{"xpm:point:clinic/2"}}
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&journal.Journal{
		Slug: "clinic", Source: []byte("context: 1\n"), Changes: []journal.Change{own},
	}, nil).Once()
	codec.EXPECT().Parse([]byte("context: 1\n")).Return(journal.Document{Changes: []journal.Change{{N: 1, Items: fromFile}}}, nil).Once()

	got, err := tr.Replay(context.Background(), "p1", "clinic", "Аналитик", 1)

	require.NoError(t, err)
	own.Items = fromFile
	require.Equal(t, &own, got.Own)
}

// Все правки с элементами — файл правок не читается.
func TestTrusted_Replay_ItemsInBase(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	items := []journal.Item{rename("Прийти", "Прийти к врачу")}
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(&journal.Journal{Slug: "clinic", Changes: []journal.Change{
		{N: 1, Action: "edit", Refs: []string{"xpm:point:clinic/2"}, Items: items},
	}}, nil).Once()

	got, err := tr.Replay(context.Background(), "p1", "clinic", "Аналитик", 1)

	require.NoError(t, err)
	require.Equal(t, &journal.Replay{Items: items, Refs: []string{"xpm:point:clinic/2"}, Version: 1}, got, "no own edits")
}

// Правки журнала по отбору — с элементами: у правки из базы без элементов — из файла правок.
func TestTrusted_ListChanges(t *testing.T) {
	t.Parallel()
	tr, repo, codec := newTrusted(t)
	fromFile := []journal.Item{rename("Прийти", "Прийти к врачу")}
	repo.EXPECT().Get(mock.Anything, "p1", "clinic").Return(legacy(), nil).Once()
	codec.EXPECT().Parse([]byte("context: 1\n")).Return(journal.Document{MapRef: "xpm:map:clinic", Changes: []journal.Change{
		{N: 1, Items: fromFile}, {N: 2, Items: []journal.Item{rename("не", "из базы")}},
	}}, nil).Once()

	got, err := tr.ListChanges(context.Background(), "p1", "clinic", journal.Selection{Desc: true})

	require.NoError(t, err)
	first := legacy().Changes[0]
	first.Items = fromFile
	require.Equal(t, &journal.Listing{Version: 2, Matched: 2, Changes: []journal.Entry{
		{Change: legacy().Changes[1], Decides: []int{}},
		{Change: first, Decides: []int{}},
	}}, got)
}

// Ключ запроса новой карты — карта, которую он завёл первой правкой её журнала; ключа нет — пусто. Ключ с другим телом
// и ключ не первой правки — им писали другое: ErrRequestReused.
func TestTrusted_Created(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	repo.EXPECT().ProjectRequest(mock.Anything, "p1", "r1").Return("zapis", 1, "h1", nil).Once()
	repo.EXPECT().ProjectRequest(mock.Anything, "p1", "r2").Return("", 0, "", journal.ErrNotFound).Once()
	repo.EXPECT().ProjectRequest(mock.Anything, "p1", "r3").Return("zapis", 2, "h1", nil).Once()

	slug, err := tr.Created(context.Background(), "p1", "r1", "h1")
	require.NoError(t, err)
	require.Equal(t, "zapis", slug)
	none, err := tr.Created(context.Background(), "p1", "r2", "h1")
	require.NoError(t, err)
	require.Empty(t, none)
	_, err = tr.Created(context.Background(), "p1", "r3", "h1")
	require.ErrorIs(t, err, journal.ErrRequestReused, "the key of a later change wrote another thing")
}

// Журнал карты встроенного проекта уходит из базы целиком, ключом проекта и карты.
func TestTrusted_DeleteJournal(t *testing.T) {
	t.Parallel()
	tr, repo, _ := newTrusted(t)
	repo.EXPECT().Delete(mock.Anything, "p1", "clinic").Return(nil).Once()

	require.NoError(t, tr.DeleteJournal(context.Background(), "p1", "clinic"))
}
