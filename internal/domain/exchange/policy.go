package exchange

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"git.stit.tech/stit-core-app/backend/internal/platform/identity"
	"git.stit.tech/stit-core-app/backend/pkg/policy"
)

type Policy struct{}

func NewPolicy() Authorizer { return &Policy{} }

// Карты проекта читает только админ.
func (p *Policy) CanReadMaps(_ context.Context, caller identity.Identity) policy.Decision {
	return adminOnly(caller)
}

// Карты из файлов загружает только админ — единственный пользователь приложения: человек или агент.
func (p *Policy) CanLoadProject(_ context.Context, caller identity.Identity) policy.Decision {
	return adminOnly(caller)
}

// Карту правит только админ.
func (p *Policy) CanEditMap(_ context.Context, caller identity.Identity) policy.Decision {
	return adminOnly(caller)
}

// bodyHash — отпечаток тела правки для ключа запроса: действие, адрес, поле и значение; пробелы разметки JSON значения
// не в счёт. Ожидаемая версия и отметка загрузки — условия записи, а не тело: повтор после обновления вида — тот же.
func bodyHash(in EditMapInput) string {
	var value bytes.Buffer
	if json.Compact(&value, in.Value) != nil {
		value.Reset()
		value.Write(in.Value)
	}
	sum := sha256.Sum256([]byte(strconv.Quote(in.Action) + strconv.Quote(in.Ref) + strconv.Quote(in.Field) +
		strconv.Quote(value.String())))
	return hex.EncodeToString(sum[:])
}

// severityError — тяжесть находки утилиты слоя, которая останавливает правку.
const severityError = "error"

// undoable — правка, которую отменяют: отменяют только свою последнюю правку, её номер — значение действия.
func undoable(own *OwnChange, value json.RawMessage) (*OwnChange, error) {
	var n int
	if json.Unmarshal(value, &n) != nil {
		return nil, ErrInvalidEdit
	}
	if own == nil || own.N != n {
		return nil, ErrUndoUnavailable
	}
	return own, nil
}

// undoesDecision — отменяют разбор: его отмена ставит карту по действующим правкам без него, а не обратными элементами.
func undoesDecision(own *OwnChange) bool {
	return own.Action == actionConfirm || own.Action == actionReject
}

// CanSyncFindings — прогон смыслового аудита шлёт только агент с правами админа: находки приходят от скилла аудита, а
// не от человека.
func (p *Policy) CanSyncFindings(_ context.Context, caller identity.Identity) policy.Decision {
	if !caller.Agent {
		return policy.Deny("only an agent syncs audit findings")
	}
	return adminOnly(caller)
}

// CanOverwriteMap — перезапись файлов карты из базы решает человек; запрос шлёт он или агент после его «да».
func (p *Policy) CanOverwriteMap(_ context.Context, caller identity.Identity) policy.Decision {
	return adminOnly(caller)
}

// canOverwrite — правки файла есть в журнале базы тем же порядком: правку узнают по времени, автору и действию.
func canOverwrite(file, base []Change) bool {
	if len(file) > len(base) {
		return false
	}
	for i, c := range file {
		if c.At != base[i].At || c.By != base[i].By || c.Action != base[i].Action {
			return false
		}
	}
	return true
}

func adminOnly(caller identity.Identity) policy.Decision {
	if caller.Role == identity.RoleAdmin {
		return policy.Allow()
	}
	return policy.Deny("admin only")
}

// loadPlan — что можно сделать с файлами карты по журналам базы base и файлов file: правку узнают по времени, автору и
// действию, по порядку. Журналы те же — без изменений, если файлы те же (same), иначе решает человек; все правки базы
// есть в файлах — загрузить; все правки файлов есть в базе — перезаписать; иначе журналы разошлись. Узнанные правки с
// другим статусом или элементами — изменённые внутри.
func loadPlan(base, file []Change, same bool) *LoadPlanReport {
	k := 0
	for k < len(base) && k < len(file) && base[k].At == file[k].At && base[k].By == file[k].By && base[k].Action == file[k].Action {
		k++
	}
	p := &LoadPlanReport{New: []int{}, ChangedInside: []int{}}
	for i := range k {
		if base[i].State != file[i].State || !slices.Equal(base[i].Refs, file[i].Refs) {
			p.ChangedInside = append(p.ChangedInside, file[i].N)
		}
	}
	switch {
	case k == len(base) && k == len(file) && same:
		p.Case = PlanUnchanged
	case k == len(base) && k == len(file):
		p.Case = PlanEither
	case k == len(base):
		p.Case, p.New = PlanLoad, numbers(file[k:])
	case k == len(file):
		p.Case = PlanOverwrite
	default:
		p.Case, p.Divergence = PlanDiverged, &Divergence{FirstOwn: base[k].N, Theirs: numbers(file[k:])}
	}
	return p
}

// numbers — номера правок по порядку.
func numbers(changes []Change) []int {
	out := make([]int, len(changes))
	for i, c := range changes {
		out[i] = c.N
	}
	return out
}

// loadStop — перенос transfer задевает неразобранную правку журнала файлов (pending — её элементы): меняет её элемент —
// остановка по элементу; переставляет дорожку, которой не было в журнале файлов, когда неразобранная правка тоже
// переставляет дорожки, — по списку. Значения — по журналу и по файлу; nil — не задевает.
func loadStop(transfer, pending []ChangeItem) *LoadStop {
	for _, it := range transfer {
		if slices.ContainsFunc(pending, func(p ChangeItem) bool { return p.Ref == it.Ref }) {
			return &LoadStop{Kind: StopElement, Ref: it.Ref, Field: it.Field, Journal: it.Before, File: it.After}
		}
	}
	if !slices.ContainsFunc(pending, laneMove) {
		return nil
	}
	for _, it := range transfer {
		added := slices.ContainsFunc(transfer, func(a ChangeItem) bool { return a.Op == opAdd && a.Field == "" && a.Ref == it.Ref })
		if laneMove(it) && !added {
			return &LoadStop{Kind: StopList, Ref: it.Ref, Journal: it.Before, File: it.After}
		}
	}
	return nil
}

// laneMove — перестановка дорожки.
func laneMove(it ChangeItem) bool { return it.Op == opMove && strings.HasPrefix(it.Ref, "xpm:lane:") }

// commentHash — отпечаток тела записи комментария для ключа запроса: вид записи, адрес новой ветки или номер ветки,
// поле и текст.
func commentHash(op, target, field, text string) string {
	sum := sha256.Sum256([]byte(strconv.Quote(op) + strconv.Quote(target) + strconv.Quote(field) + strconv.Quote(text)))
	return hex.EncodeToString(sum[:])
}

// commentTarget — можно ли начать ветку у адреса ref карты slug с полем field: адрес — элемент карты (refs) или
// неразобранной правки агента (locked), карта целиком или подготовка; поле — из полей вида fields (nil — поля вида
// не сверяются).
func commentTarget(ref, field, slug string, refs, locked, fields []string) bool {
	return !removed(ref, slug, refs, locked) && (field == "" || fields == nil || slices.Contains(fields, field))
}

// kindOf — вид элемента в адресе ref: <код>:<вид>:<карта>[/<id>].
func kindOf(ref string) string {
	_, rest, _ := strings.Cut(ref, ":")
	kind, _, _ := strings.Cut(rest, ":")
	return kind
}

// removed — элемента ref нет на карте slug: это не карта целиком и не подготовка, его нет среди адресов карты refs и
// его не держит неразобранная правка (locked) — удалённый агентом элемент остаётся на карте, пока правку не разберут.
func removed(ref, slug string, refs, locked []string) bool {
	return ref != "xpm:map:"+slug && ref != "xpm:prep:"+slug && !slices.Contains(refs, ref) && !slices.Contains(locked, ref)
}

// loadable — подтверждение загрузки по плану p: диск тот, что в показе (seen), журналы позволяют загрузить и перенос не
// задевает неразобранных правок.
func loadable(p *LoadPlanReport, seen []Fingerprint) error {
	switch {
	case !slices.Equal(p.Files, seen):
		return ErrLoadPreviewStale
	case p.Case == PlanDiverged:
		return ErrJournalDiverged
	case p.Case != PlanLoad && p.Case != PlanEither:
		return ErrLoadNotAllowed
	case p.Stop != nil && p.Stop.Kind == StopElement:
		return ErrPendingElementChanged
	case p.Stop != nil:
		return ErrPendingOrderChanged
	}
	return nil
}
