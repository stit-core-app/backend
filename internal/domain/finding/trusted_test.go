package finding_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/finding"
	"git.stit.tech/stit-core-app/backend/internal/domain/finding/mocks"
	"git.stit.tech/stit-core/golibinfra/testkit/pgtest"
)

type trustedMocks struct {
	repo  *mocks.MockFindingRepository
	codec *mocks.MockFindingsCodec
}

// newTrusted — Trusted на строгих моках: вызов, которого тест не ждёт, — провал; транзакция — та же ctx.
func newTrusted(t *testing.T) (*finding.Trusted, trustedMocks) {
	t.Helper()
	m := trustedMocks{mocks.NewMockFindingRepository(t), mocks.NewMockFindingsCodec(t)}
	return finding.NewTrusted(finding.TrustedDeps{Findings: m.repo, Codec: m.codec, Tx: pgtest.Identity{}}), m
}

const at = "2026-12-03T01:40:00+03:00"

// audited — находка смыслового аудита в файле: открыта, без ответа.
func audited(code string) finding.Finding {
	return finding.Finding{
		Key: finding.Key{Code: code, Ref: "xpm:point:clinic/3", Field: "name"}, Audit: "xpm-audit", Lens: "point-cut",
		Severity: finding.SeverityWarning, Title: "Точка названа действием", Risk: "Клиент не узнает шаг",
		Suggestion: "Назовите точку словами клиента", Evidence: "point 3: «Оформить запись»", At: at,
		State: finding.StateOpen, InFile: true,
	}
}

// machine — решение по машинной находке утилиты слоя: «Так задумано» с причиной.
func machine(code string) finding.Finding {
	return finding.Finding{
		Key: finding.Key{Code: code, Ref: "xpm:point:clinic/5"}, Audit: finding.UtilityAudit, Lens: finding.CheckLens,
		Severity: finding.SeverityWarning, Title: "XPM-C02 point 5: нет канала", Risk: "—", Suggestion: "—",
		Evidence: "xpm.py check: " + code, At: "2026-12-03T01:41:07Z", State: finding.StateAccepted,
		Decided: &finding.Decision{By: "Аналитик", At: "2026-12-03T01:55:00Z", Why: "Канал — в соседней карте"}, InFile: true,
	}
}

func run() finding.RunInput {
	return finding.RunInput{
		Audit: "xpm-audit", Lenses: []string{"point-cut", "channels"}, At: at,
		Findings: []finding.RunFinding{{
			Key: finding.Key{Code: "XPM-A12", Ref: "xpm:point:clinic/3", Field: "name"}, Lens: "point-cut",
			Severity: finding.SeverityWarning, Title: "Точка названа действием", Risk: "Клиент не узнает шаг",
			Suggestion: "Назовите точку словами клиента", Evidence: "point 3",
		}},
	}
}

func TestTrusted_ListFindings(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	want := &finding.MapFindings{Findings: []finding.Finding{audited("XPM-A12")}, Runs: []finding.Run{{Audit: "xpm-audit", Lens: "point-cut", At: at}}}
	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(want, nil).Once()

	got, err := tr.ListFindings(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, want, got)
}

// Прогон по форме уходит кодеку run.json как есть; не по форме — ErrInvalid с причиной, кодек не зовётся.
func TestTrusted_RunFile(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	m.codec.EXPECT().EncodeRun(run()).Return([]byte(`{"audit":"xpm-audit"}`), nil).Once()

	data, err := tr.RunFile(run())

	require.NoError(t, err)
	require.JSONEq(t, `{"audit":"xpm-audit"}`, string(data))
}

func TestTrusted_RunFileInvalid(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("я", 2001)
	finding1 := func(edit func(f *finding.RunFinding)) func(in *finding.RunInput) {
		return func(in *finding.RunInput) { edit(&in.Findings[0]) }
	}
	cases := map[string]func(in *finding.RunInput){
		"not an audit skill": func(in *finding.RunInput) { in.Audit = "xpm.py" },
		"no lenses":          func(in *finding.RunInput) { in.Lenses, in.Findings = nil, nil },
		"over 50 lenses":     func(in *finding.RunInput) { in.Lenses = slices.Repeat([]string{"point-cut"}, 51) },
		"check lens":         func(in *finding.RunInput) { in.Lenses = append(in.Lenses, finding.CheckLens) },
		"blank lens":         func(in *finding.RunInput) { in.Lenses = append(in.Lenses, " ") },
		"long lens":          func(in *finding.RunInput) { in.Lenses = append(in.Lenses, long) },
		"lens with NUL":      func(in *finding.RunInput) { in.Lenses = append(in.Lenses, "a\x00") },
		"over 500 refs":      func(in *finding.RunInput) { in.Refs = slices.Repeat([]string{"xpm:point:clinic/3"}, 501) },
		"empty ref in refs":  func(in *finding.RunInput) { in.Refs = []string{""} },
		"at without a zone":  func(in *finding.RunInput) { in.At = "2026-12-03T01:40:00" },
		"at of no date":      func(in *finding.RunInput) { in.At = "2026-02-30T01:40:00Z" },
		"over 500 findings": func(in *finding.RunInput) {
			for i := range 500 {
				f := in.Findings[0]
				f.Code = fmt.Sprintf("XPM-B%03d", i)
				in.Findings = append(in.Findings, f)
			}
		},
		"lens outside the run": finding1(func(f *finding.RunFinding) { f.Lens = "stages" }),
		"unknown severity":     finding1(func(f *finding.RunFinding) { f.Severity = "warning" }),
		"empty code":           finding1(func(f *finding.RunFinding) { f.Code = "" }),
		"empty ref":            finding1(func(f *finding.RunFinding) { f.Ref = "" }),
		"field with NUL":       finding1(func(f *finding.RunFinding) { f.Field = "\x00" }),
		"empty title":          finding1(func(f *finding.RunFinding) { f.Title = "" }),
		"empty risk":           finding1(func(f *finding.RunFinding) { f.Risk = "" }),
		"empty suggestion":     finding1(func(f *finding.RunFinding) { f.Suggestion = "" }),
		"long evidence":        finding1(func(f *finding.RunFinding) { f.Evidence = long }),
		"repeated key": func(in *finding.RunInput) {
			in.Findings = append(in.Findings, in.Findings[0])
		},
	}
	for name, edit := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr, _ := newTrusted(t)
			in := run()
			edit(&in)

			_, err := tr.RunFile(in)

			require.ErrorIs(t, err, finding.ErrInvalid)
		})
	}
	// Без поля, с границами и с 2000 знаками в тексте прогон по форме.
	tr, m := newTrusted(t)
	in := run()
	in.Refs, in.Findings[0].Field, in.Findings[0].Evidence = []string{"xpm:point:clinic/3"}, "", strings.Repeat("я", 2000)
	m.codec.EXPECT().EncodeRun(in).Return([]byte("{}"), nil).Once()
	_, err := tr.RunFile(in)
	require.NoError(t, err)
}

// Итог слияния заменяет записи файла в базе, метки «Нужна правка» остаются за ними; прогоны — с новым временем; тот же
// итог ничего не заменяет.
func TestTrusted_SyncFindings(t *testing.T) {
	t.Parallel()
	mark := machine("XPM-C03")
	mark.State, mark.Decided, mark.InFile = finding.StateFix, &finding.Decision{By: "Аналитик", At: at}, false
	kept := machine("XPM-C02")
	runs := []finding.Run{{Audit: "xpm-audit", Lens: "point-cut", At: at}}
	file := []byte("context: 1\n")
	updated := audited("XPM-A12")
	updated.Title = "Точка названа глаголом"
	after := &finding.MapFindings{Findings: []finding.Finding{kept, updated, mark}, Runs: runs}

	tr, m := newTrusted(t)
	m.codec.EXPECT().Parse(file).Return(finding.Document{MapRef: "xpm:map:clinic", Findings: []finding.Finding{kept, updated}}, nil).Once()
	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{kept, audited("XPM-A12"), mark}}, nil).Once()
	m.repo.EXPECT().Replace(mock.Anything, "p1", "clinic", []finding.Finding{kept, updated, mark}).Return(nil).Once()
	m.repo.EXPECT().PutRuns(mock.Anything, "p1", "clinic", runs).Return(nil).Once()
	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(after, nil).Once()

	got, changed, err := tr.SyncFindings(context.Background(), "p1", "clinic", file, runs)

	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, after, got)

	tr, m = newTrusted(t)
	m.codec.EXPECT().Parse(file).Return(finding.Document{MapRef: "xpm:map:clinic", Findings: []finding.Finding{machine("XPM-C02"), updated}}, nil).Once()
	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(after, nil).Twice()
	m.repo.EXPECT().PutRuns(mock.Anything, "p1", "clinic", runs).Return(nil).Once()

	_, changed, err = tr.SyncFindings(context.Background(), "p1", "clinic", file, runs)

	require.NoError(t, err)
	require.False(t, changed)
}

// Тот же ключ с другим ответом в файле — изменение: записи в базе заменяются.
func TestTrusted_SyncFindingsAnswerChanged(t *testing.T) {
	t.Parallel()
	before := machine("XPM-C02")
	after := before
	after.Decided = &finding.Decision{By: before.Decided.By, At: before.Decided.At, Why: "Канал — в карте дозвона"}
	file := []byte("context: 1\n")
	tr, m := newTrusted(t)
	m.codec.EXPECT().Parse(file).Return(finding.Document{MapRef: "xpm:map:clinic", Findings: []finding.Finding{after}}, nil).Once()
	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{before}}, nil).Once()
	m.repo.EXPECT().Replace(mock.Anything, "p1", "clinic", []finding.Finding{after}).Return(nil).Once()
	m.repo.EXPECT().PutRuns(mock.Anything, "p1", "clinic", []finding.Run{}).Return(nil).Once()
	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{after}}, nil).Once()

	_, changed, err := tr.SyncFindings(context.Background(), "p1", "clinic", file, []finding.Run{})

	require.NoError(t, err)
	require.True(t, changed)
}

// Записей после слияния не осталось — файла нет: записи в базе уходят, метки остаются.
func TestTrusted_SyncFindingsNoFile(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	mark := machine("XPM-C03")
	mark.State, mark.InFile = finding.StateFix, false
	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{audited("XPM-A12"), mark}}, nil).Once()
	m.repo.EXPECT().Replace(mock.Anything, "p1", "clinic", []finding.Finding{mark}).Return(nil).Once()
	m.repo.EXPECT().PutRuns(mock.Anything, "p1", "clinic", []finding.Run{}).Return(nil).Once()
	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{mark}}, nil).Once()

	_, changed, err := tr.SyncFindings(context.Background(), "p1", "clinic", nil, []finding.Run{})

	require.NoError(t, err)
	require.True(t, changed)
}

// Ответ ставит состояние, подпись, время и причину; «Отменить» снимает ответ; тот же ответ с той же причиной ничего не
// меняет. У решения по машинной находке «Отменить» убирает запись, «Нужна правка» — метка только в базе.
func TestTrusted_AnswerFinding(t *testing.T) {
	t.Parallel()
	answer := func(key finding.Key, state, why string) finding.AnswerInput {
		return finding.AnswerInput{ProjectID: "p1", Slug: "clinic", Key: key, State: state, Why: why, By: "Аналитик", At: "2026-12-03T02:00:00Z"}
	}
	open, decided := audited("XPM-A12"), machine("XPM-C02")
	accepted := open
	accepted.State, accepted.Decided = finding.StateAccepted, &finding.Decision{By: "Аналитик", At: "2026-12-03T02:00:00Z", Why: "Так назвал владелец"}
	fixMark := decided
	fixMark.State, fixMark.Decided, fixMark.InFile = finding.StateFix, &finding.Decision{By: "Аналитик", At: "2026-12-03T02:00:00Z"}, false
	reopened := accepted
	reopened.State, reopened.Decided = finding.StateOpen, nil
	reasoned := accepted
	reasoned.Decided = &finding.Decision{By: "Аналитик", At: "2026-12-03T02:00:00Z", Why: "Так решили на встрече"}

	cases := []struct {
		name    string
		current finding.Finding
		in      finding.AnswerInput
		want    finding.Finding
		changed bool
		expect  func(m trustedMocks)
	}{
		{"accepted", open, answer(open.Key, finding.StateAccepted, "Так назвал владелец"), accepted, true, func(m trustedMocks) {
			m.repo.EXPECT().Update(mock.Anything, "p1", "clinic", accepted).Return(nil).Once()
		}},
		{"same answer", accepted, answer(open.Key, finding.StateAccepted, "Так назвал владелец"), accepted, false, func(trustedMocks) {}},
		{"new reason", accepted, answer(open.Key, finding.StateAccepted, "Так решили на встрече"), reasoned, true, func(m trustedMocks) {
			m.repo.EXPECT().Update(mock.Anything, "p1", "clinic", reasoned).Return(nil).Once()
		}},
		{"undo", accepted, answer(open.Key, finding.StateOpen, ""), reopened, true, func(m trustedMocks) {
			m.repo.EXPECT().Update(mock.Anything, "p1", "clinic", reopened).Return(nil).Once()
		}},
		{"machine undo", decided, answer(decided.Key, finding.StateOpen, ""), func() finding.Finding {
			f := decided
			f.State, f.Decided = finding.StateOpen, nil
			return f
		}(), true, func(m trustedMocks) {
			m.repo.EXPECT().Delete(mock.Anything, "p1", "clinic", decided.Key).Return(nil).Once()
		}},
		{"machine fix", decided, answer(decided.Key, finding.StateFix, ""), fixMark, true, func(m trustedMocks) {
			m.repo.EXPECT().Update(mock.Anything, "p1", "clinic", fixMark).Return(nil).Once()
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tr, m := newTrusted(t)
			m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{audited("XPM-A01"), tc.current}}, nil).Once()
			tc.expect(m)

			got, changed, err := tr.AnswerFinding(context.Background(), tc.in)

			require.NoError(t, err)
			require.Equal(t, tc.changed, changed)
			require.Equal(t, tc.want, *got)
		})
	}
}

func TestTrusted_AnswerFindingRefused(t *testing.T) {
	t.Parallel()
	open := audited("XPM-A12")
	cases := map[string]struct {
		in   finding.AnswerInput
		want error
	}{
		"no such finding":  {finding.AnswerInput{Key: finding.Key{Code: "XPM-A99"}, State: finding.StateFix}, finding.ErrNotFound},
		"not in the check": {finding.AnswerInput{Key: finding.Key{Code: "XPM-C09", Ref: "xpm:point:clinic/5"}, State: finding.StateFix}, finding.ErrNotFound},
		"unknown answer":   {finding.AnswerInput{Key: open.Key, State: "закрыта"}, finding.ErrInvalid},
		"blank reason":     {finding.AnswerInput{Key: open.Key, State: finding.StateFalse, Why: " "}, finding.ErrInvalid},
		"no reason":        {finding.AnswerInput{Key: open.Key, State: finding.StateFalse}, finding.ErrWhyRequired},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr, m := newTrusted(t)
			m.repo.EXPECT().List(mock.Anything, "", "").Return(&finding.MapFindings{Findings: []finding.Finding{open}}, nil).Once()
			switch name {
			case "no such finding":
				m.repo.EXPECT().Check(mock.Anything, "", "").Return(nil, nil).Once()
			case "not in the check":
				m.repo.EXPECT().Check(mock.Anything, "", "").Return(&finding.Check{CheckedAt: checkedAt, Items: []finding.CheckItem{
					{Key: finding.Key{Code: "XPM-C09", Ref: "xpm:point:clinic/6"}, Severity: finding.SeverityHint, Title: "другой элемент"},
				}}, nil).Once()
			}

			_, _, err := tr.AnswerFinding(context.Background(), tc.in)

			require.ErrorIs(t, err, tc.want)
		})
	}
}

// checkedAt — время проверки карты утилитой слоя в тестах.
var checkedAt = time.Date(2026, 12, 3, 1, 41, 7, 0, time.UTC)

// checkItem — находка проверки code у точки 5: предупреждение, строка утилиты.
func checkItem(code string) finding.CheckItem {
	return finding.CheckItem{Key: finding.Key{Code: code, Ref: "xpm:point:clinic/5"}, Severity: finding.SeverityWarning, Title: "нет канала"}
}

// Находка последней проверки, на которую в базе ещё нет ответа: «Так задумано» и «Находка ложная» — запись файла по
// канону (утилита, луч check, строка утилиты, «—», основание — код, время — проверки), «Нужна правка» — метка только в
// базе; «Отменить» ничего не меняет и не пишет.
func TestTrusted_AnswerFindingFromCheck(t *testing.T) {
	t.Parallel()
	item := checkItem("XPM-C02")
	check := &finding.Check{Revision: 3, CheckedAt: checkedAt, Items: []finding.CheckItem{checkItem("XPM-C01"), item}}
	record := func(state, why string, inFile bool) finding.Finding {
		f := finding.Finding{
			Key: item.Key, Audit: finding.UtilityAudit, Lens: finding.CheckLens, Severity: finding.SeverityWarning,
			Title: "нет канала", Risk: "—", Suggestion: "—", Evidence: "xpm.py check: XPM-C02", At: "2026-12-03T01:41:07Z",
			State: state, InFile: inFile,
		}
		if state != finding.StateOpen {
			f.Decided = &finding.Decision{By: "Аналитик", At: "2026-12-03T02:00:00Z", Why: why}
		}
		return f
	}
	cases := []struct {
		name    string
		state   string
		why     string
		want    finding.Finding
		changed bool
	}{
		{"accepted", finding.StateAccepted, "Канал — в соседней карте", record(finding.StateAccepted, "Канал — в соседней карте", true), true},
		{"false", finding.StateFalse, "Канал есть", record(finding.StateFalse, "Канал есть", true), true},
		{"fix", finding.StateFix, "", record(finding.StateFix, "", false), true},
		{"open", finding.StateOpen, "", record(finding.StateOpen, "", false), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tr, m := newTrusted(t)
			m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{audited("XPM-A01")}}, nil).Once()
			m.repo.EXPECT().Check(mock.Anything, "p1", "clinic").Return(check, nil).Once()
			if tc.changed {
				m.repo.EXPECT().Append(mock.Anything, "p1", "clinic", tc.want).Return(nil).Once()
			}

			got, changed, err := tr.AnswerFinding(context.Background(), finding.AnswerInput{
				ProjectID: "p1", Slug: "clinic", Key: item.Key, State: tc.state, Why: tc.why, By: "Аналитик",
				At: "2026-12-03T02:00:00Z", Acts: []string{"XPM-C06"},
			})

			require.NoError(t, err)
			require.Equal(t, tc.changed, changed)
			require.Equal(t, tc.want, *got)
		})
	}
}

// Ошибку проверки исправляют в карте, правило с признаком act закрывает действие: ответ на них — ErrAnswerNotAllowed,
// из базы или из проверки; «Отменить» прежний ответ снимает. Находки аудита отвечают при любой тяжести.
func TestTrusted_AnswerFindingNotAllowed(t *testing.T) {
	t.Parallel()
	failed := finding.CheckItem{Key: finding.Key{Code: "XPM-E01", Ref: "xpm:point:clinic/9"}, Severity: finding.SeverityError, Title: "нет узла"}
	acted := checkItem("XPM-C06")
	check := &finding.Check{Revision: 1, CheckedAt: checkedAt, Items: []finding.CheckItem{failed, acted}}
	for _, key := range []finding.Key{failed.Key, acted.Key} {
		t.Run(key.Code, func(t *testing.T) {
			t.Parallel()
			tr, m := newTrusted(t)
			m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{}}, nil).Once()
			m.repo.EXPECT().Check(mock.Anything, "p1", "clinic").Return(check, nil).Once()

			_, _, err := tr.AnswerFinding(context.Background(), finding.AnswerInput{
				ProjectID: "p1", Slug: "clinic", Key: key, State: finding.StateFix, Acts: []string{"XPM-C06"},
			})

			require.ErrorIs(t, err, finding.ErrAnswerNotAllowed)
		})
	}
	t.Run("stored", func(t *testing.T) {
		t.Parallel()
		decided := machine("XPM-C06")
		tr, m := newTrusted(t)
		m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{decided}}, nil).Twice()
		m.repo.EXPECT().Delete(mock.Anything, "p1", "clinic", decided.Key).Return(nil).Once()
		in := finding.AnswerInput{ProjectID: "p1", Slug: "clinic", Key: decided.Key, State: finding.StateFalse, Why: "x", Acts: []string{"XPM-C06"}}

		_, _, err := tr.AnswerFinding(context.Background(), in)
		require.ErrorIs(t, err, finding.ErrAnswerNotAllowed)
		in.State, in.Why = finding.StateOpen, ""
		got, changed, err := tr.AnswerFinding(context.Background(), in)

		require.NoError(t, err)
		require.True(t, changed, "undo removes a decision the rule does not take")
		require.Equal(t, finding.StateOpen, got.State)
	})
	t.Run("audit", func(t *testing.T) {
		t.Parallel()
		severe := audited("XPM-C06")
		severe.Severity = finding.SeverityError
		accepted := severe
		accepted.State, accepted.Decided = finding.StateAccepted, &finding.Decision{Why: "Так задумано"}
		tr, m := newTrusted(t)
		m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{severe}}, nil).Once()
		m.repo.EXPECT().Update(mock.Anything, "p1", "clinic", accepted).Return(nil).Once()

		got, _, err := tr.AnswerFinding(context.Background(), finding.AnswerInput{
			ProjectID: "p1", Slug: "clinic", Key: severe.Key, State: finding.StateAccepted, Why: "Так задумано", Acts: []string{"XPM-C06"},
		})

		require.NoError(t, err)
		require.Equal(t, accepted, *got)
	})
}

// Итог проверки — как в базе; проверки не было — nil.
func TestTrusted_LastCheck(t *testing.T) {
	t.Parallel()
	check := &finding.Check{Revision: 2, CheckedAt: checkedAt, Items: []finding.CheckItem{checkItem("XPM-C02")}}
	tr, m := newTrusted(t)
	m.repo.EXPECT().Check(mock.Anything, "p1", "clinic").Return(check, nil).Once()

	got, err := tr.LastCheck(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, check, got)
}

// Новый итог проверки запоминается, и метки «Нужна правка» у машинных находок, которых проверка больше не даёт,
// уходят; метки, которые она даёт, записи файла и находки аудита остаются. Итог не новее запомненного ничего не трогает.
func TestTrusted_RecordCheck(t *testing.T) {
	t.Parallel()
	mark := func(code string) finding.Finding {
		f := machine(code)
		f.State, f.Decided, f.InFile = finding.StateFix, &finding.Decision{By: "Аналитик", At: "2026-12-03T02:00:00Z"}, false
		return f
	}
	kept, gone := mark("XPM-C02"), mark("XPM-C03")
	c := finding.Check{Revision: 4, CheckedAt: checkedAt, Items: []finding.CheckItem{checkItem("XPM-C02")}}
	tr, m := newTrusted(t)
	m.repo.EXPECT().PutCheck(mock.Anything, "p1", "clinic", c).Return(true, nil).Once()
	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{
		Findings: []finding.Finding{audited("XPM-A12"), machine("XPM-C04"), kept, gone},
	}, nil).Once()
	m.repo.EXPECT().Delete(mock.Anything, "p1", "clinic", gone.Key).Return(nil).Once()

	require.NoError(t, tr.RecordCheck(context.Background(), "p1", "clinic", c))

	older, m := newTrusted(t)
	m.repo.EXPECT().PutCheck(mock.Anything, "p1", "clinic", c).Return(false, nil).Once()
	require.NoError(t, older.RecordCheck(context.Background(), "p1", "clinic", c))
}

// Итог проверки не по форме — ErrInvalid, база не тронута.
func TestTrusted_RecordCheckInvalid(t *testing.T) {
	t.Parallel()
	item := checkItem("XPM-C02")
	with := func(change func(c *finding.Check)) finding.Check {
		c := finding.Check{Revision: 1, CheckedAt: checkedAt, Items: []finding.CheckItem{item}}
		change(&c)
		return c
	}
	cases := map[string]finding.Check{
		"negative revision": with(func(c *finding.Check) { c.Revision = -1 }),
		"no time":           with(func(c *finding.Check) { c.CheckedAt = time.Time{} }),
		"no code":           with(func(c *finding.Check) { c.Items[0].Code = "" }),
		"no ref":            with(func(c *finding.Check) { c.Items[0].Ref = " " }),
		"utility severity":  with(func(c *finding.Check) { c.Items[0].Severity = "warning" }),
		"no line":           with(func(c *finding.Check) { c.Items[0].Title = "" }),
		"repeated key":      with(func(c *finding.Check) { c.Items = append(c.Items, item) }),
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr, _ := newTrusted(t)

			require.ErrorIs(t, tr.RecordCheck(context.Background(), "p1", "clinic", c), finding.ErrInvalid)
		})
	}
	zero := with(func(c *finding.Check) { c.Revision = 0 })
	tr, m := newTrusted(t)
	m.repo.EXPECT().PutCheck(mock.Anything, "p1", "clinic", zero).Return(true, nil).Once()
	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{}, nil).Once()
	require.NoError(t, tr.RecordCheck(context.Background(), "p1", "clinic", zero), "zero revision is a check")
}

// Файл находок — записи файла по порядку без меток; записей нет — файла нет.
func TestTrusted_ExportFindings(t *testing.T) {
	t.Parallel()
	mark := machine("XPM-C03")
	mark.State, mark.InFile = finding.StateFix, false
	tr, m := newTrusted(t)
	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{audited("XPM-A12"), mark}}, nil).Once()
	m.codec.EXPECT().Encode("xpm:map:clinic", []finding.Finding{audited("XPM-A12")}).Return([]byte("context: 1\n"), nil).Once()

	data, err := tr.ExportFindings(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.Equal(t, []byte("context: 1\n"), data)

	m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{mark}}, nil).Once()
	data, err = tr.ExportFindings(context.Background(), "p1", "clinic")
	require.NoError(t, err)
	require.Nil(t, data)
}

// Загрузка берёт записи файла как есть, с ответами; файла нет — находок нет.
func TestTrusted_PrepareFindings(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	record := audited("XPM-A12")
	record.InFile = false
	m.codec.EXPECT().Parse([]byte("context: 1\n")).Return(finding.Document{MapRef: "xpm:map:clinic", Findings: []finding.Finding{record, machine("XPM-C02")}}, nil).Once()

	got, err := tr.PrepareFindings(context.Background(), "clinic", []byte("context: 1\n"))

	require.NoError(t, err)
	require.Equal(t, []finding.Finding{audited("XPM-A12"), machine("XPM-C02")}, got)

	got, err = tr.PrepareFindings(context.Background(), "clinic", nil)
	require.NoError(t, err)
	require.Equal(t, []finding.Finding{}, got)
}

// Запись файла не по схеме общего контекста — ErrInvalidFile с номером записи; номер формата — как сказал кодек.
func TestTrusted_PrepareFindingsInvalid(t *testing.T) {
	t.Parallel()
	edit := func(change func(f *finding.Finding)) finding.Document {
		f := audited("XPM-A12")
		change(&f)
		return finding.Document{MapRef: "xpm:map:clinic", Findings: []finding.Finding{f}}
	}
	long := strings.Repeat("я", 2001)
	cases := map[string]finding.Document{
		"other map":         {MapRef: "xpm:map:other", Findings: []finding.Finding{}},
		"empty code":        edit(func(f *finding.Finding) { f.Code = "" }),
		"blank ref":         edit(func(f *finding.Finding) { f.Ref = " " }),
		"field with NUL":    edit(func(f *finding.Finding) { f.Field = "\x00" }),
		"empty audit":       edit(func(f *finding.Finding) { f.Audit = "" }),
		"empty lens":        edit(func(f *finding.Finding) { f.Lens = "" }),
		"unknown severity":  edit(func(f *finding.Finding) { f.Severity = "info" }),
		"empty title":       edit(func(f *finding.Finding) { f.Title = "" }),
		"empty risk":        edit(func(f *finding.Finding) { f.Risk = "" }),
		"long suggestion":   edit(func(f *finding.Finding) { f.Suggestion = long }),
		"empty evidence":    edit(func(f *finding.Finding) { f.Evidence = "" }),
		"at without a zone": edit(func(f *finding.Finding) { f.At = "2026-12-03 01:40" }),
		"unknown state": edit(func(f *finding.Finding) {
			f.State, f.Decided = "закрыта", &finding.Decision{By: "Аналитик", At: at}
		}),
		"open with decided":   edit(func(f *finding.Finding) { f.Decided = &finding.Decision{By: "Аналитик", At: at} }),
		"fix without decided": edit(func(f *finding.Finding) { f.State = finding.StateFix }),
		"decided by nobody": edit(func(f *finding.Finding) {
			f.State, f.Decided = finding.StateFix, &finding.Decision{At: at}
		}),
		"decided at no time": edit(func(f *finding.Finding) {
			f.State, f.Decided = finding.StateFix, &finding.Decision{By: "Аналитик", At: "вчера"}
		}),
		"reason with NUL": edit(func(f *finding.Finding) {
			f.State, f.Decided = finding.StateFix, &finding.Decision{By: "Аналитик", At: at, Why: "\x00"}
		}),
		"accepted without a reason": edit(func(f *finding.Finding) {
			f.State, f.Decided = finding.StateAccepted, &finding.Decision{By: "Аналитик", At: at}
		}),
		"repeated key": {MapRef: "xpm:map:clinic", Findings: []finding.Finding{audited("XPM-A12"), audited("XPM-A12")}},
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tr, m := newTrusted(t)
			m.codec.EXPECT().Parse([]byte("x")).Return(doc, nil).Once()

			_, err := tr.PrepareFindings(context.Background(), "clinic", []byte("x"))

			require.ErrorIs(t, err, finding.ErrInvalidFile)
		})
	}
	tr, m := newTrusted(t)
	m.codec.EXPECT().Parse([]byte("x")).Return(finding.Document{}, finding.ErrFormatVersionMismatch).Once()
	_, err := tr.PrepareFindings(context.Background(), "clinic", []byte("x"))
	require.ErrorIs(t, err, finding.ErrFormatVersionMismatch)
}

// Загрузка заменяет находки карты, метки уходят; прогоны аудита — по записям смыслового аудита: аудит, луч и последнее
// время, решения по машинным находкам прогонов не дают.
func TestTrusted_SaveFindings(t *testing.T) {
	t.Parallel()
	earlier, later, other := audited("XPM-A01"), audited("XPM-A12"), audited("XPM-A20")
	earlier.At, later.At = "2026-12-02T23:00:00Z", "2026-12-03T00:30:00+03:00"
	other.Lens, other.At = "channels", "2026-12-01T10:00:00Z"
	findings := []finding.Finding{later, machine("XPM-C02"), earlier, other}
	tr, m := newTrusted(t)
	m.repo.EXPECT().Replace(mock.Anything, "p1", "clinic", findings).Return(nil).Once()
	m.repo.EXPECT().ReplaceRuns(mock.Anything, "p1", "clinic", []finding.Run{
		{Audit: "xpm-audit", Lens: "point-cut", At: "2026-12-02T23:00:00Z"},
		{Audit: "xpm-audit", Lens: "channels", At: "2026-12-01T10:00:00Z"},
	}).Return(nil).Once()
	m.repo.EXPECT().DeleteCheck(mock.Anything, "p1", "clinic").Return(nil).Once()

	require.NoError(t, tr.SaveFindings(context.Background(), "p1", "clinic", findings))
}

func TestTrusted_UntouchedFindings(t *testing.T) {
	t.Parallel()
	tr, m := newTrusted(t)
	m.repo.EXPECT().Untouched(mock.Anything, "p1", "clinic").Return(true, nil).Once()

	untouched, err := tr.UntouchedFindings(context.Background(), "p1", "clinic")

	require.NoError(t, err)
	require.True(t, untouched)
}

// errorPath — путь метода к исходу порта: исходы outcomes (nil — у пути один исход без ошибки порта).
type errorPath struct {
	outcomes []error
	call     func(t *testing.T, outcome error) error
}

// На каждом исходе своих портов метод Trusted отдаёт ровно ошибки своей строки TrustedErrors и сбои
// инфраструктуры; каждая ошибка строки достижима.
func TestTrusted_ErrorsAreDeclared(t *testing.T) {
	t.Parallel()
	infra := errors.New("db down")
	list := func(m trustedMocks, outcome error) {
		m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{audited("XPM-A12")}}, outcome).Once()
	}
	sync := func(t *testing.T, arrange func(m trustedMocks)) error {
		tr, m := newTrusted(t)
		arrange(m)
		_, _, err := tr.SyncFindings(context.Background(), "p1", "clinic", nil, nil)
		return err
	}
	answer := func(t *testing.T, in finding.AnswerInput, arrange func(m trustedMocks)) error {
		tr, m := newTrusted(t)
		list(m, nil)
		arrange(m)
		in.ProjectID, in.Slug = "p1", "clinic"
		_, _, err := tr.AnswerFinding(context.Background(), in)
		return err
	}
	key := audited("XPM-A12").Key
	calls := map[string][]errorPath{
		"ListFindings": {{[]error{infra}, func(t *testing.T, outcome error) error {
			tr, m := newTrusted(t)
			m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.ListFindings(context.Background(), "p1", "clinic")
			return err
		}}},
		"RunFile": {
			{nil, func(t *testing.T, _ error) error {
				tr, _ := newTrusted(t)
				_, err := tr.RunFile(finding.RunInput{})
				return err
			}},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.codec.EXPECT().EncodeRun(run()).Return(nil, outcome).Once()
				_, err := tr.RunFile(run())
				return err
			}},
		},
		"SyncFindings": {
			{[]error{finding.ErrInvalidFile, finding.ErrFormatVersionMismatch}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.codec.EXPECT().Parse([]byte("x")).Return(finding.Document{}, outcome).Once()
				_, _, err := tr.SyncFindings(context.Background(), "p1", "clinic", []byte("x"), nil)
				return err
			}},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				return sync(t, func(m trustedMocks) { list(m, outcome) })
			}},
			{[]error{infra, finding.ErrNotFound}, func(t *testing.T, outcome error) error {
				return sync(t, func(m trustedMocks) {
					list(m, nil)
					m.repo.EXPECT().Replace(mock.Anything, "p1", "clinic", []finding.Finding{}).Return(outcome).Once()
				})
			}},
			{[]error{infra, finding.ErrNotFound}, func(t *testing.T, outcome error) error {
				return sync(t, func(m trustedMocks) {
					list(m, nil)
					m.repo.EXPECT().Replace(mock.Anything, "p1", "clinic", []finding.Finding{}).Return(nil).Once()
					m.repo.EXPECT().PutRuns(mock.Anything, "p1", "clinic", []finding.Run(nil)).Return(outcome).Once()
				})
			}},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				return sync(t, func(m trustedMocks) {
					list(m, nil)
					m.repo.EXPECT().Replace(mock.Anything, "p1", "clinic", []finding.Finding{}).Return(nil).Once()
					m.repo.EXPECT().PutRuns(mock.Anything, "p1", "clinic", []finding.Run(nil)).Return(nil).Once()
					m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
				})
			}},
		},
		"AnswerFinding": {
			{[]error{infra}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
				_, _, err := tr.AnswerFinding(context.Background(), finding.AnswerInput{ProjectID: "p1", Slug: "clinic"})
				return err
			}},
			{nil, func(t *testing.T, _ error) error {
				return answer(t, finding.AnswerInput{Key: finding.Key{Code: "XPM-A99"}}, func(m trustedMocks) {
					m.repo.EXPECT().Check(mock.Anything, "p1", "clinic").Return(nil, nil).Once()
				})
			}},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				return answer(t, finding.AnswerInput{Key: finding.Key{Code: "XPM-A99"}}, func(m trustedMocks) {
					m.repo.EXPECT().Check(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
				})
			}},
			{nil, func(t *testing.T, _ error) error {
				failed := finding.CheckItem{Key: finding.Key{Code: "XPM-E01", Ref: "xpm:map:clinic"}, Severity: finding.SeverityError, Title: "x"}
				return answer(t, finding.AnswerInput{Key: failed.Key, State: finding.StateFix}, func(m trustedMocks) {
					m.repo.EXPECT().Check(mock.Anything, "p1", "clinic").Return(&finding.Check{CheckedAt: checkedAt, Items: []finding.CheckItem{failed}}, nil).Once()
				})
			}},
			{[]error{infra, finding.ErrNotFound}, func(t *testing.T, outcome error) error {
				item := checkItem("XPM-C02")
				return answer(t, finding.AnswerInput{Key: item.Key, State: finding.StateFix}, func(m trustedMocks) {
					m.repo.EXPECT().Check(mock.Anything, "p1", "clinic").Return(&finding.Check{CheckedAt: checkedAt, Items: []finding.CheckItem{item}}, nil).Once()
					m.repo.EXPECT().Append(mock.Anything, "p1", "clinic", mock.Anything).Return(outcome).Once()
				})
			}},
			{nil, func(t *testing.T, _ error) error {
				return answer(t, finding.AnswerInput{Key: key, State: "закрыта"}, func(trustedMocks) {})
			}},
			{nil, func(t *testing.T, _ error) error {
				return answer(t, finding.AnswerInput{Key: key, State: finding.StateAccepted}, func(trustedMocks) {})
			}},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				return answer(t, finding.AnswerInput{Key: key, State: finding.StateFix}, func(m trustedMocks) {
					m.repo.EXPECT().Update(mock.Anything, "p1", "clinic", mock.Anything).Return(outcome).Once()
				})
			}},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{machine("XPM-C02")}}, nil).Once()
				m.repo.EXPECT().Delete(mock.Anything, "p1", "clinic", machine("XPM-C02").Key).Return(outcome).Once()
				_, _, err := tr.AnswerFinding(context.Background(), finding.AnswerInput{
					ProjectID: "p1", Slug: "clinic", Key: machine("XPM-C02").Key, State: finding.StateOpen,
				})
				return err
			}},
		},
		"ExportFindings": {
			{[]error{infra}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
				_, err := tr.ExportFindings(context.Background(), "p1", "clinic")
				return err
			}},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				list(m, nil)
				m.codec.EXPECT().Encode("xpm:map:clinic", mock.Anything).Return(nil, outcome).Once()
				_, err := tr.ExportFindings(context.Background(), "p1", "clinic")
				return err
			}},
		},
		"PrepareFindings": {{[]error{finding.ErrInvalidFile, finding.ErrFormatVersionMismatch}, func(t *testing.T, outcome error) error {
			tr, m := newTrusted(t)
			m.codec.EXPECT().Parse([]byte("x")).Return(finding.Document{}, outcome).Once()
			_, err := tr.PrepareFindings(context.Background(), "clinic", []byte("x"))
			return err
		}}},
		"SaveFindings": {
			{[]error{infra, finding.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.repo.EXPECT().Replace(mock.Anything, "p1", "clinic", []finding.Finding{}).Return(outcome).Once()
				return tr.SaveFindings(context.Background(), "p1", "clinic", []finding.Finding{})
			}},
			{[]error{infra, finding.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.repo.EXPECT().Replace(mock.Anything, "p1", "clinic", []finding.Finding{}).Return(nil).Once()
				m.repo.EXPECT().ReplaceRuns(mock.Anything, "p1", "clinic", []finding.Run{}).Return(outcome).Once()
				return tr.SaveFindings(context.Background(), "p1", "clinic", []finding.Finding{})
			}},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.repo.EXPECT().Replace(mock.Anything, "p1", "clinic", []finding.Finding{}).Return(nil).Once()
				m.repo.EXPECT().ReplaceRuns(mock.Anything, "p1", "clinic", []finding.Run{}).Return(nil).Once()
				m.repo.EXPECT().DeleteCheck(mock.Anything, "p1", "clinic").Return(outcome).Once()
				return tr.SaveFindings(context.Background(), "p1", "clinic", []finding.Finding{})
			}},
		},
		"LastCheck": {{[]error{infra}, func(t *testing.T, outcome error) error {
			tr, m := newTrusted(t)
			m.repo.EXPECT().Check(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
			_, err := tr.LastCheck(context.Background(), "p1", "clinic")
			return err
		}}},
		"RecordCheck": {
			{nil, func(t *testing.T, _ error) error {
				tr, _ := newTrusted(t)
				return tr.RecordCheck(context.Background(), "p1", "clinic", finding.Check{Revision: -1})
			}},
			{[]error{infra, finding.ErrNotFound}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.repo.EXPECT().PutCheck(mock.Anything, "p1", "clinic", mock.Anything).Return(false, outcome).Once()
				return tr.RecordCheck(context.Background(), "p1", "clinic", finding.Check{CheckedAt: checkedAt})
			}},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				tr, m := newTrusted(t)
				m.repo.EXPECT().PutCheck(mock.Anything, "p1", "clinic", mock.Anything).Return(true, nil).Once()
				m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(nil, outcome).Once()
				return tr.RecordCheck(context.Background(), "p1", "clinic", finding.Check{CheckedAt: checkedAt})
			}},
			{[]error{infra}, func(t *testing.T, outcome error) error {
				mark := machine("XPM-C03")
				mark.State, mark.InFile = finding.StateFix, false
				tr, m := newTrusted(t)
				m.repo.EXPECT().PutCheck(mock.Anything, "p1", "clinic", mock.Anything).Return(true, nil).Once()
				m.repo.EXPECT().List(mock.Anything, "p1", "clinic").Return(&finding.MapFindings{Findings: []finding.Finding{mark}}, nil).Once()
				m.repo.EXPECT().Delete(mock.Anything, "p1", "clinic", mark.Key).Return(outcome).Once()
				return tr.RecordCheck(context.Background(), "p1", "clinic", finding.Check{CheckedAt: checkedAt})
			}},
		},
		"UntouchedFindings": {{[]error{infra}, func(t *testing.T, outcome error) error {
			tr, m := newTrusted(t)
			m.repo.EXPECT().Untouched(mock.Anything, "p1", "clinic").Return(false, outcome).Once()
			_, err := tr.UntouchedFindings(context.Background(), "p1", "clinic")
			return err
		}}},
	}
	typ := reflect.TypeFor[*finding.Trusted]()
	methods := make([]string, typ.NumMethod())
	for i := range typ.NumMethod() {
		methods[i] = typ.Method(i).Name
	}
	slices.Sort(methods)
	require.Equal(t, methods, slices.Sorted(maps.Keys(finding.TrustedErrors)), "every method of Trusted has its line in TrustedErrors")
	require.Equal(t, methods, slices.Sorted(maps.Keys(calls)), "every method of Trusted has its outcomes here")
	for name, paths := range calls {
		var produced []error
		for _, p := range paths {
			for _, outcome := range append([]error{nil}, p.outcomes...)[min(len(p.outcomes), 1):] {
				err := p.call(t, outcome)
				require.Error(t, err, "%s: outcome %v", name, outcome)
				if errors.Is(err, infra) {
					require.Equal(t, infra, outcome, "%s: an infrastructure failure comes from the port", name)
					continue
				}
				i := slices.IndexFunc(finding.TrustedErrors[name], func(e error) bool { return errors.Is(err, e) })
				require.NotEqual(t, -1, i, "%v is not in TrustedErrors[%q]", err, name)
				produced = append(produced, finding.TrustedErrors[name][i])
			}
		}
		for _, listed := range finding.TrustedErrors[name] {
			require.Contains(t, produced, listed, "TrustedErrors[%q] lists %v, which the method never returns", name, listed)
		}
	}
}
