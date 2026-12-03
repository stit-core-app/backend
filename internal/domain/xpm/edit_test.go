package xpm_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/mapfile"
)

// clinic — карта клиники в виде писателя и она же по элементам.
func clinic(t *testing.T) ([]byte, xpm.Elements) {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("infra", "mapfile", "testdata", "format", "clinic.yaml"))
	require.NoError(t, err)
	cur, err := mapfile.New().Elements(src, "clinic")
	require.NoError(t, err)
	return src, cur
}

// Новый узел получает следующий номер своего вида — больше любого в карте и в журнале, у точки «7.1» номер 7; id
// и вид узла ставит адрес, они идут первыми полями. Узел с id в адресе — с этим id.
func TestPlan_AddNode(t *testing.T) {
	t.Parallel()
	_, cur := clinic(t)
	tests := []struct {
		name  string
		ref   string
		value string
		taken []string
		want  xpm.Item
	}{
		{"a point", "xpm:point:clinic", `{"lane":"patient","name":"Звонок"}`, nil, xpm.Item{
			Ref: "xpm:point:clinic/18", Op: xpm.OpAdd, After: raw(`{"id":"18","type":"point","lane":"patient","name":"Звонок"}`),
		}},
		{
			"a point after a removed one", "xpm:point:clinic/", `{"lane":"patient","name":"Звонок"}`,
			[]string{"xpm:point:clinic/18", "xpm:point:clinic/20.1", "xpm:map:clinic"},
			xpm.Item{
				Ref: "xpm:point:clinic/21", Op: xpm.OpAdd, After: raw(`{"id":"21","type":"point","lane":"patient","name":"Звонок"}`),
			},
		},
		{"a trigger", "xpm:trigger:clinic", `{ "type": "trigger", "lane": "admin", "name": "Есть окно?" }`, nil, xpm.Item{
			Ref: "xpm:trigger:clinic/Т4", Op: xpm.OpAdd, After: raw(`{"id":"Т4", "type": "trigger", "lane": "admin", "name": "Есть окно?" }`),
		}},
		{"an event", "xpm:event:clinic", `{}`, []string{"xpm:point:clinic/С9"}, xpm.Item{
			Ref: "xpm:event:clinic/С10", Op: xpm.OpAdd, After: raw(`{"id":"С10","type":"event"}`),
		}},
		{"a point with its id", "xpm:point:clinic/40", `{"lane":"lab","name":"Проба"}`, nil, xpm.Item{
			Ref: "xpm:point:clinic/40", Op: xpm.OpAdd, After: raw(`{"id":"40","type":"point","lane":"lab","name":"Проба"}`),
		}},
		{"a lane with its id", "xpm:lane:clinic/nurse", `{"name":"Медсестра","kind":"актор"}`, nil, xpm.Item{
			Ref: "xpm:lane:clinic/nurse", Op: xpm.OpAdd, After: raw(`{"id":"nurse","name":"Медсестра","kind":"актор"}`),
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := xpm.Plan("clinic", cur, tc.taken, xpm.Edit{Action: xpm.ActionAdd, Ref: tc.ref, Value: raw(tc.value)})

			require.NoError(t, err)
			require.Equal(t, []xpm.Item{tc.want}, got)
			require.True(t, json.Valid(got[0].After))
		})
	}
}

// Поле первого уровня: поля не было — добавление, пустое значение — удаление поля, иначе — изменение; паспорт, линии и
// легенда — поля карты.
func TestPlan_EditField(t *testing.T) {
	t.Parallel()
	_, cur := clinic(t)
	tests := []struct {
		name  string
		ref   string
		field string
		value string
		want  xpm.Item
	}{
		{"change", "xpm:point:clinic/17", "name", `"Рекомендации"`, xpm.Item{
			Ref: "xpm:point:clinic/17", Field: "name", Op: xpm.OpChange, Before: raw(`"Рекомендации на руках"`), After: raw(`"Рекомендации"`),
		}},
		{"add", "xpm:point:clinic/17", "note", `"со слов врача"`, xpm.Item{
			Ref: "xpm:point:clinic/17", Field: "note", Op: xpm.OpAdd, After: raw(`"со слов врача"`),
		}},
		{"clear with null", "xpm:event:clinic/С6", "note", `null`, xpm.Item{
			Ref: "xpm:event:clinic/С6", Field: "note", Op: xpm.OpRemove, Before: raw(`"Отзывы пока не проектируем"`),
		}},
		{"clear with nothing", "xpm:event:clinic/С6", "at", ``, xpm.Item{
			Ref: "xpm:event:clinic/С6", Field: "at", Op: xpm.OpRemove, Before: raw(`18`),
		}},
		{"a passport field", "xpm:map:clinic", "position", `"Директор сети"`, xpm.Item{
			Ref: "xpm:map:clinic", Field: "position", Op: xpm.OpChange,
			Before: raw(`"Руководитель сети, который отвечает за доступность врачей"`), After: raw(`"Директор сети"`),
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := xpm.Plan("clinic", cur, nil, xpm.Edit{Action: xpm.ActionEdit, Ref: tc.ref, Field: tc.field, Value: raw(tc.value)})

			require.NoError(t, err)
			require.Equal(t, []xpm.Item{tc.want}, got)
		})
	}
}

// Таблица решений без подписей веток — правка клиента, который их не знает, — берёт подписи с карты: у строки с теми же
// ячейками и переходом, затем у первой с тем же переходом, а строка карты отдаёт подпись одной строке; подпись встаёт
// за переход. Своя подпись, переход, которого на карте нет, строка без перехода и строка не объект остаются как есть, а
// таблица, которой не досталось ни одной подписи, — как пришла, байт в байт. Те же строки без подписей — то же значение.
func TestPlan_EditTableKeepsLabels(t *testing.T) {
	t.Parallel()
	cur := xpm.Elements{Values: map[string]json.RawMessage{
		"xpm:map:s": raw(`{"name":"Карта","status":"draft"}`),
		"xpm:trigger:s/Т1": raw(`{"id":"Т1","type":"trigger","table":{"columns":["Окно"],"rows":[` +
			`{"cells":["есть"],"to":"2","label":"Да"},{"cells":["нет"],"to":"3","label":"Нет"},` +
			`{"cells":["позже"],"to":"3","label":"Потом"}]}}`),
	}}
	tests := []struct{ name, value, after string }{
		{
			"the same cells first",
			`{"columns":["Окно"],"rows":[{"cells":["позже"],"to":"3"},{"cells":["нет"],"to":"3"}]}`,
			`{"columns":["Окно"],"rows":[{"cells":["позже"],"to":"3","label":"Потом"},{"cells":["нет"],"to":"3","label":"Нет"}]}`,
		},
		{
			"a label goes once",
			`{"columns":["Окно"],"rows":[{"cells":["нет"],"to":"3"},{"cells":["никогда"],"to":"3"}]}`,
			`{"columns":["Окно"],"rows":[{"cells":["нет"],"to":"3","label":"Нет"},{"cells":["никогда"],"to":"3","label":"Потом"}]}`,
		},
		{
			"after the branch, the rest as it came",
			`{ "rows": [ {"to": "2" , "cells": ["есть"]} ], "columns": ["Окно"] }`,
			`{ "rows":[{"to": "2","label":"Да" , "cells": ["есть"]}], "columns": ["Окно"] }`,
		},
		{
			"nothing to carry",
			`{"columns":["Окно"],"rows":[{"cells":["есть"],"to":"2","label":"Есть окно"},{"cells":["нет"],"to":"9"},{"cells":["нет"]},"строка"]}`,
			`{"columns":["Окно"],"rows":[{"cells":["есть"],"to":"2","label":"Есть окно"},{"cells":["нет"],"to":"9"},{"cells":["нет"]},"строка"]}`,
		},
		{"not a table", `"таблица"`, `"таблица"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := xpm.Plan("s", cur, nil, xpm.Edit{Action: xpm.ActionEdit, Ref: "xpm:trigger:s/Т1", Field: "table", Value: raw(tc.value)})

			require.NoError(t, err)
			require.Len(t, got, 1)
			require.Equal(t, xpm.OpChange, got[0].Op)
			require.Equal(t, tc.after, string(got[0].After))
		})
	}
	same := `{"columns":["Окно"],"rows":[{"cells":["есть"],"to":"2"},{"cells":["нет"],"to":"3"},{"cells":["позже"],"to":"3"}]}`
	_, err := xpm.Plan("s", cur, nil, xpm.Edit{Action: xpm.ActionEdit, Ref: "xpm:trigger:s/Т1", Field: "table", Value: raw(same)})
	require.ErrorIs(t, err, xpm.ErrNothingChanged, "the labels of the map stay")
}

// Узел уходит вместе со своими линиями: поле links карты — список без них; узел без линий и не узел — одной записью;
// удаление поля — правка поля пустым значением.
func TestPlan_Remove(t *testing.T) {
	t.Parallel()
	_, cur := clinic(t)
	var links []json.RawMessage
	require.NoError(t, json.Unmarshal(raw(field(t, cur, "xpm:map:clinic", "links")), &links))
	kept := []json.RawMessage{}
	for _, l := range links {
		var ends struct{ From, To string }
		require.NoError(t, json.Unmarshal(l, &ends))
		if ends.From != "16" && ends.To != "16" {
			kept = append(kept, l)
		}
	}
	require.Len(t, kept, len(links)-3)
	after, err := json.Marshal(kept)
	require.NoError(t, err)

	got, err := xpm.Plan("clinic", cur, nil, xpm.Edit{Action: xpm.ActionRemove, Ref: "xpm:point:clinic/16"})

	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, []string{"xpm:map:clinic", "links", xpm.OpChange}, []string{got[0].Ref, got[0].Field, got[0].Op})
	require.JSONEq(t, field(t, cur, "xpm:map:clinic", "links"), string(got[0].Before))
	require.JSONEq(t, string(after), string(got[0].After))
	require.Equal(t, xpm.Item{Ref: "xpm:point:clinic/16", Op: xpm.OpRemove, Before: cur.Values["xpm:point:clinic/16"]}, got[1])

	for ref, value := range map[string]string{"xpm:event:clinic/С6": "", "xpm:lane:clinic/lab": "null"} {
		got, err := xpm.Plan("clinic", cur, nil, xpm.Edit{Action: xpm.ActionRemove, Ref: ref, Value: raw(value)})
		require.NoError(t, err)
		require.Equal(t, []xpm.Item{{Ref: ref, Op: xpm.OpRemove, Before: cur.Values[ref]}}, got)
	}
	got, err = xpm.Plan("clinic", cur, nil, xpm.Edit{Action: xpm.ActionRemove, Ref: "xpm:event:clinic/С6", Field: "role"})
	require.NoError(t, err)
	require.Equal(t, []xpm.Item{{Ref: "xpm:event:clinic/С6", Field: "role", Op: xpm.OpRemove, Before: raw(`"зарубка"`)}}, got)
}

// Отказы: правка не по виду, элемента или поля нет, id занят, значение то же, карта устойчивая.
func TestPlan_Refused(t *testing.T) {
	t.Parallel()
	_, cur := clinic(t)
	stable := xpm.Elements{Values: map[string]json.RawMessage{"xpm:map:clinic": raw(`{"name":"x","status":"stable"}`)}}
	point := `{"lane":"patient","name":"Звонок"}`
	tests := []struct {
		name string
		cur  xpm.Elements
		edit xpm.Edit
		want error
	}{
		{"unknown action", cur, xpm.Edit{Action: "rename", Ref: "xpm:point:clinic/1"}, xpm.ErrInvalidEdit},
		{"unknown action on the map", cur, xpm.Edit{Action: "rename", Ref: "xpm:map:clinic"}, xpm.ErrInvalidEdit},
		{"add a node not an object", cur, xpm.Edit{Action: xpm.ActionAdd, Ref: "xpm:lane:clinic", Value: raw(`"Медсестра"`)}, xpm.ErrInvalidEdit},
		{"another map", cur, xpm.Edit{Action: xpm.ActionEdit, Ref: "xpm:point:atlas/1", Field: "name", Value: raw(`"a"`)}, xpm.ErrInvalidEdit},
		{"another map whole", cur, xpm.Edit{Action: xpm.ActionEdit, Ref: "xpm:map:atlas", Field: "name", Value: raw(`"a"`)}, xpm.ErrInvalidEdit},
		{"not an address", cur, xpm.Edit{Action: xpm.ActionEdit, Ref: "point 1", Field: "name", Value: raw(`"a"`)}, xpm.ErrInvalidEdit},
		{"another layer", cur, xpm.Edit{Action: xpm.ActionEdit, Ref: "sim:point:clinic/1", Field: "name", Value: raw(`"a"`)}, xpm.ErrInvalidEdit},
		{"unknown kind", cur, xpm.Edit{Action: xpm.ActionAdd, Ref: "xpm:barrier:clinic/b1", Value: raw(`{}`)}, xpm.ErrInvalidEdit},
		{"unknown kind without id", cur, xpm.Edit{Action: xpm.ActionAdd, Ref: "xpm:barrier:clinic", Value: raw(`{}`)}, xpm.ErrInvalidEdit},
		{"not JSON", cur, xpm.Edit{Action: xpm.ActionEdit, Ref: "xpm:point:clinic/1", Field: "name", Value: raw(`{`)}, xpm.ErrInvalidEdit},
		{"add the map", cur, xpm.Edit{Action: xpm.ActionAdd, Ref: "xpm:map:clinic", Value: raw(`{}`)}, xpm.ErrInvalidEdit},
		{"add a field", cur, xpm.Edit{Action: xpm.ActionAdd, Ref: "xpm:point:clinic", Field: "name", Value: raw(point)}, xpm.ErrInvalidEdit},
		{"add a bad id", cur, xpm.Edit{Action: xpm.ActionAdd, Ref: "xpm:lane:clinic/a b", Value: raw(`{"name":"x"}`)}, xpm.ErrInvalidEdit},
		{"add with id in the value", cur, xpm.Edit{Action: xpm.ActionAdd, Ref: "xpm:point:clinic", Value: raw(`{"id":"30"}`)}, xpm.ErrInvalidEdit},
		{"add with another type", cur, xpm.Edit{Action: xpm.ActionAdd, Ref: "xpm:point:clinic", Value: raw(`{"type":"event"}`)}, xpm.ErrInvalidEdit},
		{"add a lane with a type", cur, xpm.Edit{Action: xpm.ActionAdd, Ref: "xpm:lane:clinic/nurse", Value: raw(`{"type":"lane"}`)}, xpm.ErrInvalidEdit},
		{"add not an object", cur, xpm.Edit{Action: xpm.ActionAdd, Ref: "xpm:point:clinic", Value: raw(`"Звонок"`)}, xpm.ErrInvalidEdit},
		{"add a taken id", cur, xpm.Edit{Action: xpm.ActionAdd, Ref: "xpm:lane:clinic/lab", Value: raw(`{"name":"x"}`)}, xpm.ErrIDTaken},
		{"add an id of another node", cur, xpm.Edit{Action: xpm.ActionAdd, Ref: "xpm:event:clinic/1", Value: raw(`{}`)}, xpm.ErrIDTaken},
		{"edit without a field", cur, xpm.Edit{Action: xpm.ActionEdit, Ref: "xpm:point:clinic/1", Value: raw(point)}, xpm.ErrInvalidEdit},
		{"edit the id", cur, xpm.Edit{Action: xpm.ActionEdit, Ref: "xpm:point:clinic/1", Field: "id", Value: raw(`"30"`)}, xpm.ErrInvalidEdit},
		{"edit the node type", cur, xpm.Edit{Action: xpm.ActionEdit, Ref: "xpm:point:clinic/1", Field: "type", Value: raw(`"event"`)}, xpm.ErrInvalidEdit},
		{"edit the map status", cur, xpm.Edit{Action: xpm.ActionEdit, Ref: "xpm:map:clinic", Field: "status", Value: raw(`"stable"`)}, xpm.ErrInvalidEdit},
		{"edit no element", cur, xpm.Edit{Action: xpm.ActionEdit, Ref: "xpm:point:clinic/99", Field: "name", Value: raw(`"a"`)}, xpm.ErrElementNotFound},
		{"edit the same value", cur, xpm.Edit{Action: xpm.ActionEdit, Ref: "xpm:point:clinic/17", Field: "name", Value: raw(`"Рекомендации на руках"`)}, xpm.ErrNothingChanged},
		{"clear no field", cur, xpm.Edit{Action: xpm.ActionEdit, Ref: "xpm:point:clinic/17", Field: "note", Value: raw(`null`)}, xpm.ErrNothingChanged},
		{"remove with a value", cur, xpm.Edit{Action: xpm.ActionRemove, Ref: "xpm:point:clinic/17", Value: raw(`{}`)}, xpm.ErrInvalidEdit},
		{"remove the map", cur, xpm.Edit{Action: xpm.ActionRemove, Ref: "xpm:map:clinic"}, xpm.ErrInvalidEdit},
		{"remove no element", cur, xpm.Edit{Action: xpm.ActionRemove, Ref: "xpm:zone:clinic/z9"}, xpm.ErrElementNotFound},
		{"remove the node type", cur, xpm.Edit{Action: xpm.ActionRemove, Ref: "xpm:point:clinic/17", Field: "type"}, xpm.ErrInvalidEdit},
		{"a stable map", stable, xpm.Edit{Action: xpm.ActionEdit, Ref: "xpm:map:clinic", Field: "name", Value: raw(`"a"`)}, xpm.ErrMapStable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := xpm.Plan("clinic", tc.cur, nil, tc.edit)

			require.ErrorIs(t, err, tc.want)
			require.Nil(t, got)
		})
	}
}

// Узел без линий в карте без поля links — одной записью: линий нет — нечего и менять.
func TestPlan_RemoveNodeWithoutLinks(t *testing.T) {
	t.Parallel()
	cur := els([]string{"a"}, "xpm:map:m", `{"name":"x","status":"draft"}`, "xpm:point:m/1", `{"id":"1","type":"point"}`)

	got, err := xpm.Plan("m", cur, nil, xpm.Edit{Action: xpm.ActionRemove, Ref: "xpm:point:m/1"})

	require.NoError(t, err)
	require.Equal(t, []xpm.Item{{Ref: "xpm:point:m/1", Op: xpm.OpRemove, Before: raw(`{"id":"1","type":"point"}`)}}, got)
}

// field — значение поля элемента ref карты строкой JSON.
func field(t *testing.T, cur xpm.Elements, ref, name string) string {
	t.Helper()
	var obj map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(cur.Values[ref], &obj))
	return string(obj[name])
}
