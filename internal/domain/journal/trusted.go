package journal

import (
	"context"
	"errors"

	"go.uber.org/fx"

	"git.stit.tech/stit-core/golibinfra/pgkit"
)

type TrustedDeps struct {
	fx.In

	Journals JournalRepository
	Codec    JournalCodec
	Tx       pgkit.Transactor
}

// Trusted — операции journal для обмена с файлами и чтения карт, без policy: решение принял вызывающий, и берут их
// только адаптеры module/ потребителей (archtest).
type Trusted struct {
	d TrustedDeps
}

// TrustedErrors — ошибки каждого метода Trusted, кроме сбоев инфраструктуры: адаптер потребителя переводит ошибки
// методов, которые зовёт; перечень держат тест Trusted и archtest.
var TrustedErrors = map[string][]error{
	"PrepareJournal": {ErrInvalidJournal, ErrFormatVersionMismatch},
	"SaveJournal":    {ErrNotFound},
	"Journal":        {ErrNotFound},
	"Heads":          {ErrNotFound},
	"Record": {
		ErrNotFound, ErrStale, ErrLocked, ErrInvalidChange, ErrInvalidJournal, ErrFormatVersionMismatch, ErrRequestReused,
	},
	"Replay":      {ErrNotFound, ErrInvalidJournal, ErrFormatVersionMismatch},
	"Recorded":    {ErrNotFound, ErrRequestReused},
	"ListChanges": {ErrNotFound, ErrInvalidJournal, ErrFormatVersionMismatch},
}

func NewTrusted(d TrustedDeps) *Trusted { return &Trusted{d: d} }

// PrepareJournal — журнал карты slug проекта из файла map.changes.yaml как есть: номера, время, авторы и разбор правок
// — из файла; source nil — файла нет, журнал пуст. Только разбор и проверки, без базы: в базу журнал кладёт
// SaveJournal.
func (t *Trusted) PrepareJournal(_ context.Context, projectID, slug string, source []byte) (*Journal, error) {
	doc := Document{MapRef: "xpm:map:" + slug}
	if source != nil {
		var err error
		if doc, err = t.d.Codec.Parse(source); err != nil {
			return nil, err
		}
	}
	return NewJournal(projectID, slug, doc, source)
}

// SaveJournal — журнал заменяет прежний журнал карты в транзакции вызывающего. Нет проекта — ErrNotFound.
func (t *Trusted) SaveJournal(ctx context.Context, j *Journal) error {
	return t.d.Tx.WithTx(ctx, func(txCtx context.Context) error { return t.d.Journals.Save(txCtx, j) })
}

// Journal — журнал карты slug проекта: версия, неразобранные правки и занятые элементы.
func (t *Trusted) Journal(ctx context.Context, projectID, slug string) (*Journal, error) {
	return t.d.Journals.Get(ctx, projectID, slug)
}

// ListChanges — правки журнала карты slug проекта по отбору s страницей, со счётчиками всего журнала; правки из базы без
// элементов берут их из файла правок журнала.
func (t *Trusted) ListChanges(ctx context.Context, projectID, slug string, s Selection) (*Listing, error) {
	j, err := t.d.Journals.Get(ctx, projectID, slug)
	if err == nil {
		err = withItems(j, t.d.Codec)
	}
	if err != nil {
		return nil, err
	}
	listing := j.Select(s)
	return &listing, nil
}

// Heads — журналы карт slugs проекта без правок по slug: версия, последняя правка и число неразобранных — те же, что
// у Journal.Pending; журналов, которых нет в базе, в ответе нет.
func (t *Trusted) Heads(ctx context.Context, projectID string, slugs []string) (map[string]Head, error) {
	return t.d.Journals.Heads(ctx, projectID, slugs, []string{StateAssumed, StateCollision})
}

// Replay — журнал карты slug проекта для её правки: элементы действующих правок по порядку, адреса всех элементов
// журнала и последняя правка автора by. Правки из базы без элементов берут их из файла правок журнала.
func (t *Trusted) Replay(ctx context.Context, projectID, slug, by string) (*Replay, error) {
	j, err := t.d.Journals.Get(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	if err := withItems(j, t.d.Codec); err != nil {
		return nil, err
	}
	return &Replay{Items: j.Effective(), Refs: j.Refs(), Own: j.LastBy(by), Version: j.Version()}, nil
}

// RecordInput — правки в журнал карты slug проекта по порядку: отложенный перенос, за ним правка. Expected — версия
// журнала, которую видел автор; RequestID — ключ запроса, пусто — без ключа.
type RecordInput struct {
	ProjectID string
	Slug      string
	Expected  int
	RequestID string
	Hash      string // отпечаток тела запроса: повтор ключа с другим — ErrRequestReused
	Drafts    []Draft
}

// Recorded — записанные правки и версия журнала после них; Replayed — ключ запроса уже был: правка — записанная по нему,
// новой записи нет.
type Recorded struct {
	Changes  []Change
	Version  int
	Replayed bool
}

// Record дописывает правки в журнал карты в транзакции вызывающего: журнал — под замком строки до её конца, файл правок
// — дозаписью в конец. Повтор ключа запроса отдаёт правку, записанную по нему; версия не та, что видел автор, —
// ErrStale.
func (t *Trusted) Record(ctx context.Context, in RecordInput) (*Recorded, error) {
	var out *Recorded
	err := t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		var err error
		out, err = record(txCtx, t.d, in)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Recorded — правка, записанная по ключу запроса requestID в журнал карты slug проекта, и версия сразу после неё;
// нет журнала или правки по ключу — ErrNotFound, тело запроса с другим отпечатком hash — ErrRequestReused. Без замка
// журнал и ключ читаются разными запросами: правка, записанная между ними, — тоже ErrNotFound, её отдаст повтор под
// замком.
func (t *Trusted) Recorded(ctx context.Context, projectID, slug, requestID, hash string) (*Recorded, error) {
	j, err := t.d.Journals.Get(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	n, stored, err := t.d.Journals.Request(ctx, j.ID, requestID)
	if err != nil {
		return nil, err
	}
	if n > len(j.Changes) {
		return nil, ErrNotFound
	}
	return replayOf(j.Changes[n-1], stored, hash)
}

// replayOf — правка ключа запроса для его повтора. Версия — сразу после неё, а не журнала сейчас: следующая правка
// автора повтора сверится с тем, что он видел. Тело с другим отпечатком — ErrRequestReused; ключ без отпечатка тело
// не сверяет.
func replayOf(c Change, stored, hash string) (*Recorded, error) {
	if stored != "" && stored != hash {
		return nil, ErrRequestReused
	}
	return &Recorded{Changes: []Change{c}, Version: c.N, Replayed: true}, nil
}

// record — правки in в журнал под замком строки: повтор ключа, сверка версии, правки по порядку, дозапись файла.
func record(ctx context.Context, d TrustedDeps, in RecordInput) (*Recorded, error) {
	if len(in.Drafts) == 0 {
		return nil, ErrInvalidChange
	}
	j, err := d.Journals.GetForUpdate(ctx, in.ProjectID, in.Slug)
	if err != nil {
		return nil, err
	}
	if in.RequestID != "" {
		n, stored, err := d.Journals.Request(ctx, j.ID, in.RequestID)
		if err == nil {
			return replayOf(j.Changes[n-1], stored, in.Hash)
		}
		if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	if in.Expected != j.Version() {
		return nil, ErrStale
	}
	changes := make([]Change, 0, len(in.Drafts))
	for _, draft := range in.Drafts {
		c, err := j.Record(draft)
		if err != nil {
			return nil, err
		}
		changes = append(changes, c)
	}
	if j.Source, err = d.Codec.Append(j.Source, j.Ref(), changes); err != nil {
		return nil, err
	}
	if err := d.Journals.Append(ctx, j, changes, in.RequestID, in.Hash); err != nil {
		return nil, err
	}
	return &Recorded{Changes: changes, Version: j.Version()}, nil
}
