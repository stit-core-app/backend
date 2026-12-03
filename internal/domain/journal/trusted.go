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
	"DeleteJournal":  {ErrNotFound},
	"Journal":        {ErrNotFound, ErrInvalidJournal, ErrFormatVersionMismatch},
	"Heads":          {ErrNotFound},
	"Record": {
		ErrNotFound, ErrVersionAhead, ErrLocked, ErrInvalidChange, ErrInvalidJournal, ErrFormatVersionMismatch,
		ErrRequestReused,
	},
	"Decide": {
		ErrNotFound, ErrChangeNotFound, ErrAlreadyDecided, ErrNotPending, ErrLocked, ErrInvalidChange, ErrInvalidJournal,
		ErrFormatVersionMismatch, ErrRequestReused,
	},
	"Replay":      {ErrNotFound, ErrInvalidJournal, ErrFormatVersionMismatch},
	"Collides":    {ErrNotFound, ErrInvalidJournal, ErrFormatVersionMismatch},
	"Recorded":    {ErrNotFound, ErrRequestReused},
	"Created":     {ErrRequestReused},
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

// DeleteJournal убирает журнал карты slug проекта с правками в транзакции вызывающего: карту встроенного проекта
// приложение берёт из образа заново. Его нет — ничего.
func (t *Trusted) DeleteJournal(ctx context.Context, projectID, slug string) error {
	return t.d.Journals.Delete(ctx, projectID, slug)
}

// Journal — журнал карты slug проекта: версия, неразобранные правки и занятые элементы; правки из базы без элементов
// берут их из файла правок журнала.
func (t *Trusted) Journal(ctx context.Context, projectID, slug string) (*Journal, error) {
	j, err := t.d.Journals.Get(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	if err := withItems(j, t.d.Codec); err != nil {
		return nil, err
	}
	return j, nil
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
// журнала, последняя правка автора by и карта, какой автор видел её на версии at, — если журнал ушёл от неё вперёд.
// Правки из базы без элементов берут их из файла правок журнала.
func (t *Trusted) Replay(ctx context.Context, projectID, slug, by string, at int) (*Replay, error) {
	j, err := t.Journal(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	own := j.LastBy(by)
	out := &Replay{Items: j.Effective(), Refs: j.Refs(), Own: own, Restore: j.Undone(own), Version: j.Version()}
	if at >= 0 && at < j.Version() {
		out.View = j.EffectiveAt(at)
		for _, c := range j.Changes[at:] {
			if c.Action == ActionPull {
				// Загрузка после вида отказала бы сверкой с диском: перенос — той же загрузки, его значения в виде уже были.
				out.View = append(out.View, c.Items...)
			}
		}
	}
	return out, nil
}

// Collides — элементы items, посчитанные на карте версии expected, пересекаются с правкой после неё: запись ляжет
// столкновением (Journal.Collides).
func (t *Trusted) Collides(ctx context.Context, projectID, slug string, expected int, items []Item) (bool, error) {
	j, err := t.Journal(ctx, projectID, slug)
	if err != nil {
		return false, err
	}
	return j.Collides(items, expected), nil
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
// — дозаписью в конец. Повтор ключа запроса отдаёт правку, записанную по нему; правка, чьи элементы после версии
// автора меняла другая, ложится столкновением; версия автора больше версии журнала — ErrVersionAhead.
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

// Created — карта проекта, которую завёл ключ запроса requestID первой правкой её журнала; ключа в журналах проекта нет
// — "". Ключ с другим отпечатком тела hash или ключ не первой правки — ErrRequestReused: им писали другое.
func (t *Trusted) Created(ctx context.Context, projectID, requestID, hash string) (string, error) {
	slug, n, stored, err := t.d.Journals.ProjectRequest(ctx, projectID, requestID)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if n != 1 || stored != hash {
		return "", ErrRequestReused
	}
	return slug, nil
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
// Отмена разбора возвращает разобранную правку к прежнему статусу в файле правок и в базе.
func record(ctx context.Context, d TrustedDeps, in RecordInput) (*Recorded, error) {
	if len(in.Drafts) == 0 {
		return nil, ErrInvalidChange
	}
	j, err := d.Journals.GetForUpdate(ctx, in.ProjectID, in.Slug)
	if err != nil {
		return nil, err
	}
	if err := withItems(j, d.Codec); err != nil {
		return nil, err
	}
	if done, err := requested(ctx, d, j, in.RequestID, in.Hash); err != nil || done != nil {
		return done, err
	}
	if in.Expected > j.Version() {
		return nil, ErrVersionAhead
	}
	changes := make([]Change, 0, len(in.Drafts))
	var reopened *Change
	for _, draft := range in.Drafts {
		c, err := j.Record(draft, in.Expected)
		if err != nil {
			return nil, err
		}
		if t := j.Reopen(c); t != nil {
			reopened = t
		}
		changes = append(changes, c)
	}
	if reopened == nil {
		j.Source, err = d.Codec.Append(j.Source, j.Ref(), changes)
	} else {
		j.Source, err = d.Codec.Decide(j.Source, j.Ref(), *reopened, changes)
	}
	if err != nil {
		return nil, err
	}
	if err := d.Journals.Append(ctx, j, changes, in.RequestID, in.Hash); err != nil {
		return nil, err
	}
	if reopened != nil {
		if err := d.Journals.SetDecided(ctx, j.ID, *reopened); err != nil {
			return nil, err
		}
	}
	return &Recorded{Changes: changes, Version: j.Version()}, nil
}

// requested — правка, записанная по ключу запроса requestID в журнал j под замком, для его повтора; nil — ключа нет
// или он пуст.
func requested(ctx context.Context, d TrustedDeps, j *Journal, requestID, hash string) (*Recorded, error) {
	if requestID == "" {
		return nil, nil
	}
	n, stored, err := d.Journals.Request(ctx, j.ID, requestID)
	switch {
	case errors.Is(err, ErrNotFound):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return replayOf(j.Changes[n-1], stored, hash)
}

// DecideInput — разбор столкновения N в журнале карты slug проекта: правки по порядку — перенос из файлов, если он
// есть, и последней — правка разбора confirm или reject. RequestID — ключ запроса, пусто — без ключа.
type DecideInput struct {
	ProjectID string
	Slug      string
	N         int
	RequestID string
	Hash      string // отпечаток тела запроса: повтор ключа с другим — ErrRequestReused
	Drafts    []Draft
}

// Decide записывает разбор столкновения в транзакции вызывающего: журнал — под замком строки до её конца, перенос —
// первым, правка разбора — в конец, у столкновения — статус и разбор в базе и в файле правок. Повтор ключа запроса
// отдаёт разбор, записанный по нему.
func (t *Trusted) Decide(ctx context.Context, in DecideInput) (*Recorded, error) {
	var out *Recorded
	err := t.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		var err error
		out, err = decide(txCtx, t.d, in)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// decide — разбор in под замком строки: повтор ключа, перенос, разбор, файл правок с разбором и статус столкновения.
func decide(ctx context.Context, d TrustedDeps, in DecideInput) (*Recorded, error) {
	if len(in.Drafts) == 0 {
		return nil, ErrInvalidChange
	}
	j, err := d.Journals.GetForUpdate(ctx, in.ProjectID, in.Slug)
	if err != nil {
		return nil, err
	}
	if err := withItems(j, d.Codec); err != nil {
		return nil, err
	}
	if done, err := requested(ctx, d, j, in.RequestID, in.Hash); err != nil || done != nil {
		return done, err
	}
	last := len(in.Drafts) - 1
	changes := make([]Change, 0, len(in.Drafts))
	for _, draft := range in.Drafts[:last] {
		c, err := j.Record(draft, j.Version())
		if err != nil {
			return nil, err
		}
		changes = append(changes, c)
	}
	c, err := j.Decide(in.N, in.Drafts[last])
	if err != nil {
		return nil, err
	}
	changes = append(changes, c)
	decided := j.Changes[in.N-1]
	if j.Source, err = d.Codec.Decide(j.Source, j.Ref(), decided, changes); err != nil {
		return nil, err
	}
	if err := d.Journals.Append(ctx, j, changes, in.RequestID, in.Hash); err != nil {
		return nil, err
	}
	if err := d.Journals.SetDecided(ctx, j.ID, decided); err != nil {
		return nil, err
	}
	return &Recorded{Changes: changes, Version: j.Version()}, nil
}
