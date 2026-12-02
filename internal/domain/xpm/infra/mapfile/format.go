package mapfile

import (
	"fmt"
	"reflect"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/platform/layeryaml"
)

// Format — map.yaml в виде писателя файлов слоя: ключи — по схеме, скаляр в поле-строке — строкой, комментарии,
// пустые строки и переносы текста автора — на месте. Карта не по схеме — ошибки Parse.
func (c Codec) Format(data []byte) ([]byte, error) {
	if _, err := c.Parse(data); err != nil {
		return nil, err
	}
	out, err := layeryaml.Format(data, reflect.TypeFor[file]())
	if err != nil {
		return nil, fmt.Errorf("%w: %w", xpm.ErrInvalidMap, err)
	}
	return out, nil
}

// ObjectType — объект поля «строка или объект»: в порядке его полей писатель ставит ключи.
func (textOr[T]) ObjectType() reflect.Type { return reflect.TypeFor[T]() }
