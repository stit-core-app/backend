package exchange

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"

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

// undoable — элементы правки, которую отменяют: отменяют только свою последнюю правку, её номер — значение действия.
func undoable(own *OwnChange, value json.RawMessage) ([]ChangeItem, error) {
	var n int
	if json.Unmarshal(value, &n) != nil {
		return nil, ErrInvalidEdit
	}
	if own == nil || own.N != n {
		return nil, ErrUndoUnavailable
	}
	return own.Items, nil
}

func adminOnly(caller identity.Identity) policy.Decision {
	if caller.Role == identity.RoleAdmin {
		return policy.Allow()
	}
	return policy.Deny("admin only")
}
