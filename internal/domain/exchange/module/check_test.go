//go:build integration

package module

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/internal/domain/project"
	"git.stit.tech/stit-core-app/backend/internal/testkit/identitytest"
)

// Проверка карты на базе: список проверяет загруженные файлы и запоминает итог, повтор без записей проверку не
// повторяет. «Так задумано» на находку проверки — решение в файле находок карты, «Нужна правка» — метка только в базе;
// правило с признаком act ответом не закрывают. После записи список проверяет файлы снова: решение и метка — из базы.
func TestMapCheck_Database(t *testing.T) {
	t.Parallel()
	db := newEditDB(t)
	uc, fork, acme, ctx, at := db.uc, db.fork, db.acme, identitytest.Admin(db.analyst), db.at
	fork.mu.Lock()
	fork.found = []project.Finding{
		{Code: "XPM-C02", Severity: "warning", Message: "нет канала", File: "map.yaml", Ref: "xpm:point:clinic/5", Field: "channel"},
		{Code: "XPM-C06", Severity: "warning", Message: "у барьера нет средств", File: "map.yaml", Ref: "xpm:point:clinic/8"},
		{Code: "XPM-C04", Severity: "info", Message: "длинное имя", File: "map.yaml", Ref: "xpm:point:clinic/3"},
	}
	fork.mu.Unlock()
	channel := exchange.FindingKey{Code: "XPM-C02", Ref: "xpm:point:clinic/5", Field: "channel"}
	barrier := exchange.FindingKey{Code: "XPM-C06", Ref: "xpm:point:clinic/8"}
	name := exchange.FindingKey{Code: "XPM-C04", Ref: "xpm:point:clinic/3"}

	listed, err := uc.ListMapFindings(ctx, acme.ID, "clinic")

	require.NoError(t, err)
	require.Equal(t, 0, listed.Check.Revision, "the files of the load")
	require.True(t, at.Equal(listed.Check.CheckedAt))
	require.Equal(t, 3, listed.Open)
	closing := map[exchange.FindingKey]string{}
	for _, f := range listed.Findings {
		closing[f.FindingKey] = f.Closing
	}
	require.Equal(t, map[exchange.FindingKey]string{
		channel: exchange.ClosingAnswer, barrier: exchange.ClosingAct, name: exchange.ClosingAnswer,
	}, closing)
	again, err := uc.ListMapFindings(ctx, acme.ID, "clinic")
	require.NoError(t, err)
	require.Equal(t, listed.Check, again.Check, "no writes since: the kept check")

	accepted, err := uc.AnswerFinding(ctx, exchange.AnswerFindingInput{
		ProjectID: acme.ID, Slug: "clinic", FindingKey: channel, Answer: exchange.FindingAccepted, Why: "Канал — в соседней карте", Seen: &at,
	})
	require.NoError(t, err)
	require.Equal(t, exchange.FindingAccepted, accepted.State)
	fix, err := uc.AnswerFinding(ctx, exchange.AnswerFindingInput{ProjectID: acme.ID, Slug: "clinic", FindingKey: name, Answer: exchange.FindingFix, Seen: &at})
	require.NoError(t, err)
	require.Equal(t, exchange.FindingFix, fix.State)
	_, err = uc.AnswerFinding(ctx, exchange.AnswerFindingInput{ProjectID: acme.ID, Slug: "clinic", FindingKey: barrier, Answer: exchange.FindingFix, Seen: &at})
	require.ErrorIs(t, err, exchange.ErrFindingAnswerNotAllowed)

	fork.mu.Lock()
	file := string(fork.files["docs/xpm/clinic/map.findings.yaml"])
	fork.mu.Unlock()
	require.Contains(t, file, "audit: xpm.py")
	require.Contains(t, file, `evidence: "xpm.py check: XPM-C02"`)
	require.NotContains(t, file, "XPM-C04", "the mark stays in the base")
	after, err := uc.ListMapFindings(ctx, acme.ID, "clinic")
	require.NoError(t, err)
	require.Positive(t, after.Check.Revision, "the files written since are checked again")
	states := map[exchange.FindingKey]string{}
	for _, f := range after.Findings {
		states[f.FindingKey] = f.State
	}
	require.Equal(t, map[exchange.FindingKey]string{
		channel: exchange.FindingAccepted, barrier: exchange.FindingOpen, name: exchange.FindingFix,
	}, states)
	require.Equal(t, 1, after.Open)
}
