package xpm_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
)

// Новый элемент без id в адресе: зона и коридор — следующий номер с буквой, больше любого в карте и журнале; дорожка,
// этап и канал — имя латиницей, как у утилиты слоя: до 24 знаков по границе слова, занятое — с «_2», без имени — вид.
func TestPlan_AddNamed(t *testing.T) {
	t.Parallel()
	_, cur := clinic(t)
	tests := []struct {
		name   string
		ref    string
		value  string
		taken  []string
		wantID string
	}{
		{"a zone", "xpm:zone:clinic", `{"kind":"серая зона","from":"1","to":"2"}`, nil, "z3"},
		{
			"a zone after a removed one", "xpm:zone:clinic", `{"kind":"белое пятно","from":"1","to":"2"}`,
			[]string{"xpm:zone:clinic/z7", "xpm:corridor:clinic/z9", "xpm:zone:clinic/zz"},
			"z8",
		},
		{"a corridor", "xpm:corridor:clinic", `{"from":"С2","event":"С3"}`, nil, "k2"},
		{"a lane", "xpm:lane:clinic", `{"name":"Медсестра","kind":"актор"}`, nil, "medsestra"},
		{"a stage", "xpm:stage:clinic", `{"name":"Ёлка: щука и съезд!","from":"1"}`, nil, "elka_shchuka_i_sezd"},
		{"a taken name", "xpm:lane:clinic", `{"name":"Lab","kind":"агент"}`, nil, "lab_2"},
		{"a name taken twice", "xpm:lane:clinic", `{"name":"lab","kind":"агент"}`, []string{"xpm:lane:clinic/lab_2"}, "lab_3"},
		{"a long name cut by a word", "xpm:channel:clinic", `{"name":"Очень длинное название канала связи"}`, nil, "ochen_dlinnoe_nazvanie"},
		{"a long word cut", "xpm:channel:clinic", `{"name":"«Абвгдеёжзийклмнопрстуфхцч»"}`, nil, "abvgdeezhziyklmnoprstufk"},
		{"a name of the limit", "xpm:channel:clinic", `{"name":"abcd efghijklmnopqrstuvw"}`, nil, "abcd_efghijklmnopqrstuvw"},
		{"no latin in the name", "xpm:channel:clinic", `{"name":"!!!"}`, nil, "channel"},
		{"no name", "xpm:channel:clinic", `{"note":"Мессенджер"}`, []string{"xpm:channel:clinic/channel"}, "channel_2"},
		{"a name not text", "xpm:stage:clinic", `{"name":5}`, nil, "stage"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := xpm.Plan("clinic", cur, tc.taken, xpm.Edit{Action: xpm.ActionAdd, Ref: tc.ref, Value: raw(tc.value)})

			require.NoError(t, err)
			require.Len(t, got, 1)
			require.Equal(t, tc.ref+"/"+tc.wantID, got[0].Ref)
			var after struct{ ID string }
			require.NoError(t, json.Unmarshal(got[0].After, &after))
			require.Equal(t, tc.wantID, after.ID)
		})
	}
}

// Линия встаёт в конец поля links карты; адрес — карта, поле — links или ничего. Две линии тока одной пары в разные
// стороны — возврат; остальное на той же паре — повтор. В карте без линий поле появляется.
func TestPlan_Connect(t *testing.T) {
	t.Parallel()
	_, cur := clinic(t)
	links := field(t, cur, "xpm:map:clinic", "links")
	tests := []struct {
		name  string
		field string
		value string
	}{
		{"a new pair", "", `{"from":"1","to":"17","type":"ток"}`},
		{"with the field", "links", `{"from":"1","to":"17","type":"взаимодействие","channel":"phone"}`},
		{"a return", "", `{"from":"6","to":"2","type":"ток","back":true}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := xpm.Plan("clinic", cur, nil, xpm.Edit{Action: xpm.ActionConnect, Ref: "xpm:map:clinic", Field: tc.field, Value: raw(tc.value)})

			require.NoError(t, err)
			require.Len(t, got, 1)
			require.Equal(t, []string{"xpm:map:clinic", "links", xpm.OpChange}, []string{got[0].Ref, got[0].Field, got[0].Op})
			require.Equal(t, links, string(got[0].Before))
			var before, after []json.RawMessage
			require.NoError(t, json.Unmarshal(got[0].Before, &before))
			require.NoError(t, json.Unmarshal(got[0].After, &after))
			require.Len(t, after, len(before)+1)
			require.JSONEq(t, tc.value, string(after[len(before)]))
		})
	}

	bare := els([]string{"a"}, "xpm:map:m", `{"name":"x","status":"draft"}`)
	got, err := xpm.Plan("m", bare, nil, xpm.Edit{Action: xpm.ActionConnect, Ref: "xpm:map:m", Value: raw(`{"from":"1","to":"2","type":"ток"}`)})
	require.NoError(t, err)
	require.Equal(t, []xpm.Item{{Ref: "xpm:map:m", Field: "links", Op: xpm.OpAdd, After: raw(`[{"from":"1","to":"2","type":"ток"}]`)}}, got)
}

// Отказы соединения: повтор линии на паре, линия не объект или без концов, петля, другое поле или адрес не карты.
func TestPlan_ConnectRefused(t *testing.T) {
	t.Parallel()
	_, cur := clinic(t)
	broken := els([]string{"a"}, "xpm:map:m", `{"name":"x","status":"draft","links":{"from":"1"}}`)
	odd := els([]string{"a"}, "xpm:map:m", `{"name":"x","status":"draft","links":[1,{"from":"1","to":"2","type":"ток"}]}`)
	tests := []struct {
		name  string
		slug  string
		cur   xpm.Elements
		ref   string
		field string
		value string
		want  error
	}{
		{"the same direction", "clinic", cur, "xpm:map:clinic", "", `{"from":"С1","to":"1","type":"взаимодействие"}`, xpm.ErrLinkExists},
		{"an interaction back over a flow", "clinic", cur, "xpm:map:clinic", "", `{"from":"6","to":"2","type":"взаимодействие"}`, xpm.ErrLinkExists},
		{"a flow back over an interaction", "clinic", cur, "xpm:map:clinic", "", `{"from":"4","to":"3","type":"ток"}`, xpm.ErrLinkExists},
		{"a link past a broken one", "m", odd, "xpm:map:m", "", `{"from":"1","to":"2","type":"ток"}`, xpm.ErrLinkExists},
		{"not an object", "clinic", cur, "xpm:map:clinic", "", `["1","17"]`, xpm.ErrInvalidEdit},
		{"no end", "clinic", cur, "xpm:map:clinic", "", `{"from":"1","type":"ток"}`, xpm.ErrInvalidEdit},
		{"no start", "clinic", cur, "xpm:map:clinic", "", `{"to":"1","type":"ток"}`, xpm.ErrInvalidEdit},
		{"a loop", "clinic", cur, "xpm:map:clinic", "", `{"from":"1","to":"1","type":"ток"}`, xpm.ErrInvalidEdit},
		{"ends not text", "clinic", cur, "xpm:map:clinic", "", `{"from":1,"to":2,"type":"ток"}`, xpm.ErrInvalidEdit},
		{"another field", "clinic", cur, "xpm:map:clinic", "name", `{"from":"1","to":"17","type":"ток"}`, xpm.ErrInvalidEdit},
		{"a node address", "clinic", cur, "xpm:point:clinic/1", "", `{"from":"1","to":"17","type":"ток"}`, xpm.ErrInvalidEdit},
		{"links not a list", "m", broken, "xpm:map:m", "", `{"from":"1","to":"2","type":"ток"}`, xpm.ErrInvalidEdit},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := xpm.Plan(tc.slug, tc.cur, nil, xpm.Edit{Action: xpm.ActionConnect, Ref: tc.ref, Field: tc.field, Value: raw(tc.value)})

			require.ErrorIs(t, err, tc.want)
			require.Nil(t, got)
		})
	}
}

// Дорожка встаёт за соседа сверху — значение его id, null — первой: элемент перестановки, как у переноса из файлов.
// Узел переходит на место {lane, row, at}: null снимает поле, поля нет — оно остаётся, на другой дорожке ряд без нового
// значения снимается; правка — только изменённые поля.
func TestPlan_Move(t *testing.T) {
	t.Parallel()
	_, cur := clinic(t)
	tests := []struct {
		name  string
		ref   string
		value string
		want  []xpm.Item
	}{
		{"a lane up", "xpm:lane:clinic/lab", `"patient"`, []xpm.Item{
			{Ref: "xpm:lane:clinic/lab", Op: xpm.OpMove, Before: raw(`"doctor"`), After: raw(`"patient"`)},
		}},
		{"a lane first", "xpm:lane:clinic/admin", `null`, []xpm.Item{
			{Ref: "xpm:lane:clinic/admin", Op: xpm.OpMove, Before: raw(`"patient"`), After: raw(`null`)},
		}},
		{"the first lane down", "xpm:lane:clinic/patient", `"lab"`, []xpm.Item{
			{Ref: "xpm:lane:clinic/patient", Op: xpm.OpMove, Before: raw(`null`), After: raw(`"lab"`)},
		}},
		{"a node to another lane", "xpm:point:clinic/2", `{"lane":"admin","at":5}`, []xpm.Item{
			{Ref: "xpm:point:clinic/2", Field: "lane", Op: xpm.OpChange, Before: raw(`"patient"`), After: raw(`"admin"`)},
			{Ref: "xpm:point:clinic/2", Field: "row", Op: xpm.OpRemove, Before: raw(`"site"`)},
			{Ref: "xpm:point:clinic/2", Field: "at", Op: xpm.OpAdd, After: raw(`5`)},
		}},
		{"a node to another lane and row", "xpm:point:clinic/2", `{"lane":"admin","row":"web"}`, []xpm.Item{
			{Ref: "xpm:point:clinic/2", Field: "lane", Op: xpm.OpChange, Before: raw(`"patient"`), After: raw(`"admin"`)},
			{Ref: "xpm:point:clinic/2", Field: "row", Op: xpm.OpChange, Before: raw(`"site"`), After: raw(`"web"`)},
		}},
		{"a node without a row to another lane", "xpm:point:clinic/17", `{"lane":"doctor"}`, []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "lane", Op: xpm.OpChange, Before: raw(`"patient"`), After: raw(`"doctor"`)},
		}},
		{"a row on the same lane", "xpm:point:clinic/3", `{"lane":"patient","row":"site"}`, []xpm.Item{
			{Ref: "xpm:point:clinic/3", Field: "row", Op: xpm.OpChange, Before: raw(`"phone"`), After: raw(`"site"`)},
		}},
		{"a column cleared", "xpm:event:clinic/С6", `{"at":null}`, []xpm.Item{
			{Ref: "xpm:event:clinic/С6", Field: "at", Op: xpm.OpRemove, Before: raw(`18`)},
		}},
		{"a column changed", "xpm:event:clinic/С6", `{"at":20}`, []xpm.Item{
			{Ref: "xpm:event:clinic/С6", Field: "at", Op: xpm.OpChange, Before: raw(`18`), After: raw(`20`)},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := xpm.Plan("clinic", cur, nil, xpm.Edit{Action: xpm.ActionMove, Ref: tc.ref, Value: raw(tc.value)})

			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

// Отказы переноса: место то же, не узел и не дорожка, поле, сосед — она сама или его нет, место не объект, дорожку
// снимают, чужое поле, элемента нет.
func TestPlan_MoveRefused(t *testing.T) {
	t.Parallel()
	_, cur := clinic(t)
	tests := []struct {
		name  string
		ref   string
		field string
		value string
		want  error
	}{
		{"a lane in place", "xpm:lane:clinic/admin", "", `"patient"`, xpm.ErrNothingChanged},
		{"the first lane in place", "xpm:lane:clinic/patient", "", `null`, xpm.ErrNothingChanged},
		{"a node in place", "xpm:event:clinic/С6", "", `{"lane":"patient","at":18}`, xpm.ErrNothingChanged},
		{"a node on its lane", "xpm:point:clinic/2", "", `{"lane":"patient"}`, xpm.ErrNothingChanged},
		{"nothing to move", "xpm:point:clinic/2", "", `{}`, xpm.ErrNothingChanged},
		{"a cleared field it has not", "xpm:point:clinic/2", "", `{"at":null}`, xpm.ErrNothingChanged},
		{"a stage", "xpm:stage:clinic/appeal", "", `{"lane":"admin"}`, xpm.ErrInvalidEdit},
		{"the map", "xpm:map:clinic", "", `{"lane":"admin"}`, xpm.ErrInvalidEdit},
		{"a field", "xpm:point:clinic/2", "lane", `{"lane":"admin"}`, xpm.ErrInvalidEdit},
		{"after itself", "xpm:lane:clinic/admin", "", `"admin"`, xpm.ErrInvalidEdit},
		{"after no lane", "xpm:lane:clinic/admin", "", `"nurse"`, xpm.ErrInvalidEdit},
		{"a lane without a neighbour", "xpm:lane:clinic/admin", "", ``, xpm.ErrInvalidEdit},
		{"a lane after a number", "xpm:lane:clinic/admin", "", `5`, xpm.ErrInvalidEdit},
		{"a place not an object", "xpm:point:clinic/2", "", `"admin"`, xpm.ErrInvalidEdit},
		{"no lane", "xpm:point:clinic/2", "", `{"lane":null}`, xpm.ErrInvalidEdit},
		{"another field", "xpm:point:clinic/2", "", `{"lane":"admin","name":"Звонок"}`, xpm.ErrInvalidEdit},
		{"no node", "xpm:point:clinic/99", "", `{"lane":"admin"}`, xpm.ErrElementNotFound},
		{"no lane to move", "xpm:lane:clinic/nurse", "", `"admin"`, xpm.ErrElementNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := xpm.Plan("clinic", cur, nil, xpm.Edit{Action: xpm.ActionMove, Ref: tc.ref, Field: tc.field, Value: raw(tc.value)})

			require.ErrorIs(t, err, tc.want)
			require.Nil(t, got)
		})
	}
}

// Отмена — обратные элементы в обратном порядке: значение каждого сейчас — то, что правка оставила; удалённое
// возвращается прежним, перестановка — назад.
func TestPlan_Undo(t *testing.T) {
	t.Parallel()
	_, cur := clinic(t)
	removed := raw(`{"id":"99","type":"point","lane":"patient","name":"Звонок"}`)
	links := raw(field(t, cur, "xpm:map:clinic", "links"))
	more := raw(`[{"from":"99","to":"1","type":"ток"}]`)
	var node map[string]any
	require.NoError(t, json.Unmarshal(cur.Values["xpm:point:clinic/17"], &node))
	sorted, err := json.Marshal(node)
	require.NoError(t, err)
	tests := []struct {
		name string
		undo []xpm.Item
		want []xpm.Item
	}{
		{"a field changed", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "name", Op: xpm.OpChange, Before: raw(`"Рекомендации"`), After: raw(`"Рекомендации на руках"`)},
		}, []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "name", Op: xpm.OpChange, Before: raw(`"Рекомендации на руках"`), After: raw(`"Рекомендации"`)},
		}},
		{"a field added", []xpm.Item{
			{Ref: "xpm:event:clinic/С6", Field: "note", Op: xpm.OpAdd, After: raw(`"Отзывы пока не проектируем"`)},
		}, []xpm.Item{
			{Ref: "xpm:event:clinic/С6", Field: "note", Op: xpm.OpRemove, Before: raw(`"Отзывы пока не проектируем"`)},
		}},
		{"a field removed", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "note", Op: xpm.OpRemove, Before: raw(`"со слов врача"`)},
		}, []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "note", Op: xpm.OpAdd, After: raw(`"со слов врача"`)},
		}},
		{"an element added", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Op: xpm.OpAdd, After: sorted},
		}, []xpm.Item{
			{Ref: "xpm:point:clinic/17", Op: xpm.OpRemove, Before: cur.Values["xpm:point:clinic/17"]},
		}},
		{"a node removed with its links", []xpm.Item{
			{Ref: "xpm:map:clinic", Field: "links", Op: xpm.OpChange, Before: more, After: links},
			{Ref: "xpm:point:clinic/99", Op: xpm.OpRemove, Before: removed},
		}, []xpm.Item{
			{Ref: "xpm:point:clinic/99", Op: xpm.OpAdd, After: removed},
			{Ref: "xpm:map:clinic", Field: "links", Op: xpm.OpChange, Before: links, After: more},
		}},
		{"a lane moved", []xpm.Item{
			{Ref: "xpm:lane:clinic/lab", Op: xpm.OpMove, Before: raw(`"admin"`), After: raw(`"doctor"`)},
		}, []xpm.Item{
			{Ref: "xpm:lane:clinic/lab", Op: xpm.OpMove, Before: raw(`"doctor"`), After: raw(`"admin"`)},
		}},
		{"the first lane moved", []xpm.Item{
			{Ref: "xpm:lane:clinic/patient", Op: xpm.OpMove, Before: raw(`"lab"`), After: raw(`null`)},
		}, []xpm.Item{
			{Ref: "xpm:lane:clinic/patient", Op: xpm.OpMove, Before: raw(`null`), After: raw(`"lab"`)},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := xpm.Plan("clinic", cur, nil, xpm.Edit{Action: xpm.ActionUndo, Ref: "xpm:map:clinic", Value: raw(`7`), Undo: tc.undo})

			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

// Отказы отмены: элемент изменили после правки — ErrElementChanged; отменять нечего, поле или адрес не карты —
// ErrInvalidEdit.
func TestPlan_UndoRefused(t *testing.T) {
	t.Parallel()
	_, cur := clinic(t)
	tests := []struct {
		name  string
		ref   string
		field string
		undo  []xpm.Item
		want  error
	}{
		{"a field changed since", "xpm:map:clinic", "", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "name", Op: xpm.OpChange, Before: raw(`"a"`), After: raw(`"b"`)},
		}, xpm.ErrElementChanged},
		{"a changed field gone", "xpm:map:clinic", "", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "note", Op: xpm.OpChange, Before: raw(`"a"`), After: raw(`"b"`)},
		}, xpm.ErrElementChanged},
		{"an added field gone", "xpm:map:clinic", "", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "note", Op: xpm.OpAdd, After: raw(`"b"`)},
		}, xpm.ErrElementChanged},
		{"a removed field back", "xpm:map:clinic", "", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "name", Op: xpm.OpRemove, Before: raw(`"a"`)},
		}, xpm.ErrElementChanged},
		{"the element of a removed field gone", "xpm:map:clinic", "", []xpm.Item{
			{Ref: "xpm:point:clinic/99", Field: "note", Op: xpm.OpRemove, Before: raw(`"a"`)},
		}, xpm.ErrElementChanged},
		{"an added element changed", "xpm:map:clinic", "", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Op: xpm.OpAdd, After: raw(`{"id":"17","type":"point","lane":"patient","name":"x"}`)},
		}, xpm.ErrElementChanged},
		{"an added element gone", "xpm:map:clinic", "", []xpm.Item{
			{Ref: "xpm:point:clinic/99", Op: xpm.OpAdd, After: raw(`{"id":"99"}`)},
		}, xpm.ErrElementChanged},
		{"a removed element back", "xpm:map:clinic", "", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Op: xpm.OpRemove, Before: raw(`{"id":"17"}`)},
		}, xpm.ErrElementChanged},
		{"a lane moved since", "xpm:map:clinic", "", []xpm.Item{
			{Ref: "xpm:lane:clinic/lab", Op: xpm.OpMove, Before: raw(`"doctor"`), After: raw(`"patient"`)},
		}, xpm.ErrElementChanged},
		{"a moved lane gone", "xpm:map:clinic", "", []xpm.Item{
			{Ref: "xpm:lane:clinic/nurse", Op: xpm.OpMove, Before: raw(`null`), After: raw(`"patient"`)},
		}, xpm.ErrElementChanged},
		{"a move not of a lane", "xpm:map:clinic", "", []xpm.Item{
			{Ref: "xpm:stage:clinic/patient", Op: xpm.OpMove, Before: raw(`"lab"`), After: raw(`null`)},
		}, xpm.ErrElementChanged},
		{"an unknown op", "xpm:map:clinic", "", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "name", Op: "замена", After: raw(`"Рекомендации на руках"`)},
		}, xpm.ErrElementChanged},
		{"an earlier item changed since", "xpm:map:clinic", "", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "name", Op: xpm.OpChange, Before: raw(`"a"`), After: raw(`"b"`)},
			{Ref: "xpm:point:clinic/17", Field: "note", Op: xpm.OpRemove, Before: raw(`"a"`)},
		}, xpm.ErrElementChanged},
		{"nothing to undo", "xpm:map:clinic", "", nil, xpm.ErrInvalidEdit},
		{"a field", "xpm:map:clinic", "links", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "note", Op: xpm.OpRemove, Before: raw(`"a"`)},
		}, xpm.ErrInvalidEdit},
		{"a node address", "xpm:point:clinic/17", "", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "note", Op: xpm.OpRemove, Before: raw(`"a"`)},
		}, xpm.ErrInvalidEdit},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := xpm.Plan("clinic", cur, nil, xpm.Edit{Action: xpm.ActionUndo, Ref: tc.ref, Field: tc.field, Undo: tc.undo})

			require.ErrorIs(t, err, tc.want)
			require.Nil(t, got)
		})
	}
}

// Подтверждение столкновения ставит в каждое место пришедшее значение, до — значение места на карте сейчас, а не то,
// что видел автор; место, где пришедшее уже стоит, и убранное, которого на карте нет, пропускаются.
func TestPlan_Confirm(t *testing.T) {
	t.Parallel()
	_, cur := clinic(t)
	added := raw(`{"id":"99","type":"point","lane":"patient","name":"Звонок"}`)
	tests := []struct {
		name     string
		incoming []xpm.Item
		want     []xpm.Item
	}{
		{"a changed field", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "name", Op: xpm.OpChange, Before: raw(`"Рекомендации"`), After: raw(`"План лечения"`)},
		}, []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "name", Op: xpm.OpChange, Before: raw(`"Рекомендации на руках"`), After: raw(`"План лечения"`)},
		}},
		{"a field the element has not", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "note", Op: xpm.OpChange, Before: raw(`"а"`), After: raw(`"со слов врача"`)},
		}, []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "note", Op: xpm.OpAdd, After: raw(`"со слов врача"`)},
		}},
		{"a removed field", []xpm.Item{
			{Ref: "xpm:event:clinic/С6", Field: "at", Op: xpm.OpRemove, Before: raw(`17`)},
		}, []xpm.Item{
			{Ref: "xpm:event:clinic/С6", Field: "at", Op: xpm.OpRemove, Before: raw(`18`)},
		}},
		{"an added element", []xpm.Item{
			{Ref: "xpm:point:clinic/99", Op: xpm.OpAdd, After: added},
		}, []xpm.Item{
			{Ref: "xpm:point:clinic/99", Op: xpm.OpAdd, After: added},
		}},
		{"a removed element", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Op: xpm.OpRemove, Before: raw(`{"id":"17"}`)},
		}, []xpm.Item{
			{Ref: "xpm:point:clinic/17", Op: xpm.OpRemove, Before: cur.Values["xpm:point:clinic/17"]},
		}},
		{"a moved lane", []xpm.Item{
			{Ref: "xpm:lane:clinic/lab", Op: xpm.OpMove, Before: raw(`"admin"`), After: raw(`"patient"`)},
		}, []xpm.Item{
			{Ref: "xpm:lane:clinic/lab", Op: xpm.OpMove, Before: raw(`"doctor"`), After: raw(`"patient"`)},
		}},
		{"only the places that differ", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "name", Op: xpm.OpChange, Before: raw(`"а"`), After: raw(`"Рекомендации на руках"`)},
			{Ref: "xpm:point:clinic/99", Op: xpm.OpRemove, Before: added},
			{Ref: "xpm:point:clinic/17", Field: "note", Op: xpm.OpRemove, Before: raw(`"а"`)},
			{Ref: "xpm:lane:clinic/admin", Op: xpm.OpMove, Before: raw(`"doctor"`), After: raw(`"patient"`)},
			{Ref: "xpm:event:clinic/С6", Field: "at", Op: xpm.OpChange, Before: raw(`17`), After: raw(`20`)},
		}, []xpm.Item{
			{Ref: "xpm:event:clinic/С6", Field: "at", Op: xpm.OpChange, Before: raw(`18`), After: raw(`20`)},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := xpm.Plan("clinic", cur, nil, xpm.Edit{Action: xpm.ActionConfirm, Ref: "xpm:map:clinic", Incoming: tc.incoming})

			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

// Отказы подтверждения: пришедшее уже на карте — ErrNothingChanged; поле элемента, которого нет, и дорожка, которой
// нет, — ErrElementNotFound; подтверждать нечего, поле или адрес не карты — ErrInvalidEdit.
func TestPlan_ConfirmRefused(t *testing.T) {
	t.Parallel()
	_, cur := clinic(t)
	name := []xpm.Item{{Ref: "xpm:point:clinic/17", Field: "name", Op: xpm.OpChange, Before: raw(`"а"`), After: raw(`"б"`)}}
	tests := []struct {
		name     string
		ref      string
		field    string
		incoming []xpm.Item
		want     error
	}{
		{"all on the map already", "xpm:map:clinic", "", []xpm.Item{
			{Ref: "xpm:point:clinic/17", Field: "name", Op: xpm.OpChange, Before: raw(`"а"`), After: raw(`"Рекомендации на руках"`)},
			{Ref: "xpm:lane:clinic/admin", Op: xpm.OpMove, Before: raw(`"doctor"`), After: raw(`"patient"`)},
		}, xpm.ErrNothingChanged},
		{"a field of no element", "xpm:map:clinic", "", []xpm.Item{
			{Ref: "xpm:point:clinic/99", Field: "name", Op: xpm.OpChange, Before: raw(`"а"`), After: raw(`"б"`)},
		}, xpm.ErrElementNotFound},
		{"no lane to move", "xpm:map:clinic", "", []xpm.Item{
			{Ref: "xpm:lane:clinic/nurse", Op: xpm.OpMove, Before: raw(`"admin"`), After: raw(`"patient"`)},
		}, xpm.ErrElementNotFound},
		{"nothing to confirm", "xpm:map:clinic", "", nil, xpm.ErrInvalidEdit},
		{"a field", "xpm:map:clinic", "name", name, xpm.ErrInvalidEdit},
		{"a node address", "xpm:point:clinic/17", "", name, xpm.ErrInvalidEdit},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := xpm.Plan("clinic", cur, nil, xpm.Edit{Action: xpm.ActionConfirm, Ref: tc.ref, Field: tc.field, Incoming: tc.incoming})

			require.ErrorIs(t, err, tc.want)
			require.Nil(t, got)
		})
	}
}
