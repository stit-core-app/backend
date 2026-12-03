package exchange

import (
	"cmp"
	"context"
	"errors"
	"path"
	"slices"

	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

// ListMapFindings — находки карты slug проекта: сколько ждут ответа, итог проверки карты, прогоны аудита по лучам и
// находки по порядку списка — «открыта», «править», потом «принята» и «ложная»; внутри — по тяжести, машинные находки
// раньше находок аудита, дальше — порядок утилиты и файла. Находки последней проверки без ответа в базе — «открыта».
func (uc *Usecase) ListMapFindings(ctx context.Context, projectID, slug string) (*FindingsView, error) {
	if err := uc.authorizeRead(ctx); err != nil {
		return nil, err
	}
	folders, err := uc.d.Folders.List(ctx, projectID)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(folders, func(f Folder) bool { return f.Slug == slug })
	if i < 0 {
		return nil, ErrMapNotFound
	}
	check, err := uc.mapCheck(ctx, projectID, folders[i])
	if err != nil {
		return nil, err
	}
	found, err := uc.d.Findings.List(ctx, projectID, slug)
	if err != nil {
		return nil, err
	}
	all := slices.Concat(unanswered(check, found.Findings), found.Findings)
	var acts []string
	if slices.ContainsFunc(all, func(f MapFinding) bool { return f.Machine }) {
		if acts, err = uc.acts(ctx, projectID); err != nil {
			return nil, err
		}
	}
	out := &FindingsView{Check: check, Audits: found.Runs, Findings: make([]FindingItem, 0, len(all))}
	for _, f := range all {
		if f.State == FindingOpen {
			out.Open++
		}
		out.Findings = append(out.Findings, item(f, acts))
	}
	slices.SortStableFunc(out.Findings, func(a, b FindingItem) int {
		return cmp.Or(cmp.Compare(stateRank(a.State), stateRank(b.State)),
			cmp.Compare(slices.Index(severities, a.Severity), slices.Index(severities, b.Severity)), machineFirst(a, b))
	})
	return out, nil
}

// severities — тяжесть находки словом канона по порядку списка.
var severities = []string{"ошибка", "предупреждение", "подсказка"}

// stateRank — место состояния в порядке списка: «открыта», «править», потом «принята» и «ложная» вместе.
func stateRank(state string) int {
	switch state {
	case FindingOpen:
		return 0
	case FindingFix:
		return 1
	}
	return 2
}

// machineFirst — решения по машинным находкам раньше находок аудита.
func machineFirst(a, b FindingItem) int {
	switch {
	case a.Machine == b.Machine:
		return 0
	case a.Machine:
		return -1
	}
	return 1
}

// item — находка списка: род — по тому, чья она. Находку аудита закрывает ответ, находку проверки — ответ, а ошибку —
// правка карты, правило из acts (признак act) — действие. Находку проверки кабинет показывает строкой утилиты целиком:
// «чем грозит», «как исправить» и основание — только у аудита.
func item(f MapFinding, acts []string) FindingItem {
	if !f.Machine {
		return FindingItem{MapFinding: f, Kind: FindingAudit, Closing: ClosingAnswer}
	}
	f.Risk, f.Suggestion, f.Evidence = "", "", ""
	closing := ClosingAnswer
	switch {
	case f.Severity == severities[0]:
		closing = ClosingFix
	case slices.Contains(acts, f.Code):
		closing = ClosingAct
	}
	return FindingItem{MapFinding: f, Kind: FindingCheck, Closing: closing}
}

// mapCheck — итог проверки карты утилитой слоя: запомненный, а когда файлы карты писались после него и лежат так, как
// их записало или загрузило приложение, — новая проверка, запомненная. Файлы изменили мимо приложения или их нет —
// заново не проверяет.
func (uc *Usecase) mapCheck(ctx context.Context, projectID string, folder Folder) (*MapCheck, error) {
	last, err := uc.d.Findings.Check(ctx, projectID, folder.Slug)
	if err != nil || last != nil && folder.WrittenRevision <= last.Revision || folder.Sync != SyncOK && folder.Sync != SyncBehind {
		return last, err
	}
	found, _, err := uc.d.Strategy.Check(ctx, projectID, folder.Slug)
	if err != nil && !errors.Is(err, ErrLayerCheckFailed) {
		return nil, err
	}
	c := MapCheck{Revision: folder.WrittenRevision, CheckedAt: uc.d.Clock.Now(), Items: checkItems(folder.Slug, found)}
	if err := uc.d.Findings.RecordCheck(ctx, projectID, folder.Slug, c); err != nil {
		return nil, err
	}
	return &c, nil
}

// checkWords — тяжесть утилиты словом канона.
var checkWords = map[string]string{"error": "ошибка", "warning": "предупреждение", "info": "подсказка"}

// checkItems — находки проверки карты slug по порядку утилиты: тяжесть словом канона, строка утилиты — с файлом, когда
// находка не о файле карты; находка без адреса — о карте целиком; ключ — один, у первой находки.
func checkItems(slug string, found []Finding) []CheckItem {
	out := make([]CheckItem, 0, len(found))
	for _, f := range found {
		key := FindingKey{Code: f.Code, Ref: cmp.Or(f.Ref, "xpm:map:"+slug), Field: f.Field}
		if slices.ContainsFunc(out, func(it CheckItem) bool { return it.FindingKey == key }) {
			continue
		}
		title := f.Message
		if name := path.Base(f.File); name != "map.yaml" {
			title = name + " · " + title
		}
		out = append(out, CheckItem{FindingKey: key, Severity: checkWords[f.Severity], Title: title})
	}
	return out
}

// unanswered — находки последней проверки c, у которых в базе base ещё нет ни ответа, ни метки: «открыта», время —
// проверки.
func unanswered(c *MapCheck, base []MapFinding) []MapFinding {
	if c == nil {
		return nil
	}
	out := make([]MapFinding, 0, len(c.Items))
	for _, it := range c.Items {
		if slices.ContainsFunc(base, func(f MapFinding) bool { return f.FindingKey == it.FindingKey }) {
			continue
		}
		out = append(out, MapFinding{
			FindingKey: it.FindingKey, Audit: utilityAudit, Lens: FindingCheck, Severity: it.Severity, Title: it.Title,
			At: stamp(c.CheckedAt), State: FindingOpen, Machine: true,
		})
	}
	return out
}

// utilityAudit — аудит машинной находки: утилита слоя.
const utilityAudit = "xpm.py"

// acts — правила утилиты слоя с признаком act: их находки закрывает действие.
func (uc *Usecase) acts(ctx context.Context, projectID string) ([]string, error) {
	rules, err := uc.d.Strategy.Rules(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, r := range rules {
		if r.Act {
			out = append(out, r.Code)
		}
	}
	return out, nil
}

// SyncAuditFindings — прогон смыслового аудита по карте: прогон сливается с находками карты помощником общей проверки
// на снимке форка с картой и находками из базы, итог — в базу; прогоны аудита по лучам — с новым временем. Изменились
// записи файла находок — запись в карту: ворота записи, как у правки, рост счётчика записей папки и файлы карты после
// неё; тот же прогон ещё раз ничего не меняет. Ответ — ключи находок по спискам помощника.
func (uc *Usecase) SyncAuditFindings(ctx context.Context, in SyncFindingsInput) (*FindingsSync, error) {
	caller, ok := identity.From(ctx)
	if !ok {
		return nil, &policy.ForbiddenError{Reason: "no identity"}
	}
	if d := uc.d.Policy.CanSyncFindings(ctx, caller); !d.IsAllowed {
		return nil, &policy.ForbiddenError{Reason: d.Reason}
	}
	run, err := uc.d.Findings.RunFile(in)
	if err != nil {
		return nil, uc.refused(ctx, in, err)
	}
	var out *FindingsSync
	var changed bool
	err = uc.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		// Замок папки — до выгрузки базы, как у правки: файлы, которые записало приложение, сверка узнаёт по ней.
		if _, err := uc.d.Folders.BeginFilesWrite(txCtx, in.ProjectID, in.Slug); err != nil {
			return err
		}
		files, err := uc.export(txCtx, in.ProjectID, in.Slug)
		if err != nil {
			return err
		}
		merged, err := uc.d.Strategy.MergeFindings(txCtx, in.ProjectID, in.Slug, files.Source, files.Findings, run)
		if err != nil {
			return err
		}
		runs := make([]FindingRun, len(in.Lenses))
		for i, lens := range in.Lenses {
			runs[i] = FindingRun{Audit: in.Audit, Lens: lens, At: in.At}
		}
		after, synced, err := uc.d.Findings.Sync(txCtx, in.ProjectID, in.Slug, merged.File, runs)
		if err != nil {
			return err
		}
		if changed = synced; changed {
			if _, err := uc.d.Folders.BeginWrite(txCtx, in.ProjectID, in.Slug, in.Seen, files); err != nil {
				return err
			}
		}
		out = syncOutcome(in, merged, after)
		return nil
	})
	if err != nil {
		return nil, uc.refused(ctx, in, err)
	}
	uc.d.Log.Info(ctx, "audit findings synced", "project_id", in.ProjectID, "map", in.Slug, "audit", in.Audit,
		"added", len(out.Added), "updated", len(out.Updated), "removed", len(out.Removed), "changed", changed)
	if changed {
		// Прогон записан: обрыв запроса клиентом не останавливает запись файлов карты.
		uc.writeFiles(context.WithoutCancel(ctx), in.ProjectID, in.Slug)
	}
	return out, nil
}

// refused — отказ прогона err; прогон не по форме — его причина в логе: Detail ответа постоянный, а причину отказа
// 4xx httpkit в лог не пишет.
func (uc *Usecase) refused(ctx context.Context, in SyncFindingsInput, err error) error {
	if errors.Is(err, ErrFindingInvalid) {
		uc.d.Log.Warn(ctx, "audit findings run refused", "project_id", in.ProjectID, "map", in.Slug, "audit", in.Audit,
			"reason", err.Error())
	}
	return err
}

// syncOutcome — итог прогона in по спискам помощника merged; Kept — находки прогона, которые после него «принята» или
// «ложная» в своих границах: их прогон не поднимает.
func syncOutcome(in SyncFindingsInput, merged *MergedFindings, after *MapFindings) *FindingsSync {
	out := &FindingsSync{
		Added: merged.Added, Updated: merged.Updated, Removed: merged.Removed, Kept: []FindingItem{}, Lost: merged.Lost,
		Taken: merged.Taken, Neighbor: merged.Neighbor, Report: merged.Report,
	}
	listed := slices.Concat(merged.Added, merged.Updated, merged.Taken, merged.Neighbor, merged.Report)
	for _, rf := range in.Findings {
		if slices.Contains(listed, rf.FindingKey) {
			continue
		}
		i := slices.IndexFunc(after.Findings, func(f MapFinding) bool { return f.FindingKey == rf.FindingKey })
		if i >= 0 && (after.Findings[i].State == FindingAccepted || after.Findings[i].State == FindingFalse) {
			out.Kept = append(out.Kept, item(after.Findings[i], nil))
		}
	}
	return out
}

// AnswerFinding — ответ на находку карты: «Нужна правка», «Так задумано» и «Находка ложная» ставят ответ с подписью и
// временем, «Отменить» снимает его. Подпись человека — его подпись, у агента, который пишет ответ со слов человека, —
// «агент». Ответ, который что-то изменил, — запись в карту: ворота записи, как у правки, рост счётчика записей папки и
// файлы карты после неё; тот же ответ с той же причиной ничего не меняет. На находку последней проверки ответ заводит
// решение по машинной находке; ошибку проверки и правило с признаком act ответом не закрывают.
func (uc *Usecase) AnswerFinding(ctx context.Context, in AnswerFindingInput) (*FindingItem, error) {
	caller, ok := identity.From(ctx)
	if !ok {
		return nil, &policy.ForbiddenError{Reason: "no identity"}
	}
	if d := uc.d.Policy.CanEditMap(ctx, caller); !d.IsAllowed {
		return nil, &policy.ForbiddenError{Reason: d.Reason}
	}
	by := loader
	if !caller.Agent {
		var err error
		if by, err = uc.d.Signatures.Name(ctx, caller.UserID); err != nil {
			return nil, err
		}
	}
	acts, err := uc.acts(ctx, in.ProjectID)
	if err != nil {
		return nil, err
	}
	var out *MapFinding
	var changed bool
	err = uc.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		if _, err := uc.d.Folders.BeginFilesWrite(txCtx, in.ProjectID, in.Slug); err != nil {
			return err
		}
		files, err := uc.export(txCtx, in.ProjectID, in.Slug)
		if err != nil {
			return err
		}
		if out, changed, err = uc.d.Findings.Answer(txCtx, in, by, stamp(uc.d.Clock.Now()), acts); err != nil || !changed {
			return err
		}
		_, err = uc.d.Folders.BeginWrite(txCtx, in.ProjectID, in.Slug, in.Seen, files)
		return err
	})
	if err != nil {
		return nil, err
	}
	uc.d.Log.Info(ctx, "finding answered", "project_id", in.ProjectID, "map", in.Slug, "code", in.Code, "answer", in.Answer,
		"changed", changed)
	if changed {
		uc.writeFiles(context.WithoutCancel(ctx), in.ProjectID, in.Slug)
	}
	answered := item(*out, acts)
	return &answered, nil
}

// adoptFindings — переход к находкам в базе: у карт, у которых в базе ещё нет ни находок, ни прогонов аудита, а файл
// находок лежит и не менялся против отпечатка папки, находки берутся из файла. Отказ карты — в лог, остальные идут.
func (uc *Usecase) adoptFindings(ctx context.Context) error {
	folders, err := uc.d.Folders.WithFindings(ctx)
	if err != nil {
		return err
	}
	for _, f := range folders {
		adopted, err := uc.adopt(ctx, f.ProjectID, f.Slug)
		switch {
		case err != nil:
			uc.d.Log.Warn(ctx, "map findings not taken from the file", "project_id", f.ProjectID, "map", f.Slug, "error", err)
		case adopted:
			uc.d.Log.Info(ctx, "map findings taken from the file", "project_id", f.ProjectID, "map", f.Slug)
		}
	}
	return nil
}

// adopt — находки карты slug из её файла находок под замком папки, когда в базе их ещё нет, а файл — тот, что папка
// видела при последней загрузке или записи; true — взяты.
func (uc *Usecase) adopt(ctx context.Context, projectID, slug string) (bool, error) {
	adopted := false
	err := uc.d.Tx.WithTx(ctx, func(txCtx context.Context) error {
		if _, err := uc.d.Folders.BeginFilesWrite(txCtx, projectID, slug); err != nil {
			return err
		}
		untouched, err := uc.d.Findings.Untouched(txCtx, projectID, slug)
		if err != nil || !untouched {
			return err
		}
		ff, err := uc.d.Folders.Browse(txCtx, projectID, slug)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(ff.Files, func(f BrowseFile) bool { return path.Base(f.Name) == "map.findings.yaml" })
		if i < 0 || ff.Files[i].Absent || ff.Files[i].Unreadable || !ff.Files[i].Tracked || ff.Files[i].Changed {
			return nil
		}
		save, err := uc.d.Findings.PrepareFindings(txCtx, projectID, slug, ff.Files[i].Data)
		if err != nil {
			return err
		}
		adopted = true
		return save(txCtx)
	})
	return adopted && err == nil, err
}
