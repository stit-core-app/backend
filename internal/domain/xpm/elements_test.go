package xpm_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
)

// els — карта s по элементам: значения по адресу в порядке пар, дорожки — по порядку.
func els(lanes []string, pairs ...string) xpm.Elements {
	out := xpm.Elements{Values: map[string]json.RawMessage{}, Refs: []string{}, Lanes: lanes}
	for i := 0; i+1 < len(pairs); i += 2 {
		out.Values[pairs[i]], out.Refs = json.RawMessage(pairs[i+1]), append(out.Refs, pairs[i])
	}
	return out
}

func raw(s string) json.RawMessage { return json.RawMessage(s) }

// Журнал объясняет карту, когда значения элементов те же по данным и дорожки в том же порядке; порядок остальных
// элементов и запись JSON не важны.
func TestElements_Explains(t *testing.T) {
	t.Parallel()
	base := els([]string{"a", "b"}, "xpm:lane:s/a", `{"id":"a","name":"А"}`, "xpm:lane:s/b", `{"id":"b"}`,
		"xpm:point:s/1", `{"id":"1","n":1}`)
	tests := []struct {
		name string
		to   xpm.Elements
		want bool
	}{
		{"same data, other key order and order of points", els([]string{"a", "b"}, "xpm:point:s/1", `{"n":1.0,"id":"1"}`,
			"xpm:lane:s/b", `{"id":"b"}`, "xpm:lane:s/a", `{"name":"А","id":"a"}`), true},
		{"lanes in another order", els([]string{"b", "a"}, "xpm:lane:s/a", `{"id":"a","name":"А"}`, "xpm:lane:s/b",
			`{"id":"b"}`, "xpm:point:s/1", `{"id":"1","n":1}`), false},
		{"a value differs", els([]string{"a", "b"}, "xpm:lane:s/a", `{"id":"a","name":"Б"}`, "xpm:lane:s/b", `{"id":"b"}`,
			"xpm:point:s/1", `{"id":"1","n":1}`), false},
		{"another element", els([]string{"a", "b"}, "xpm:lane:s/a", `{"id":"a","name":"А"}`, "xpm:lane:s/b", `{"id":"b"}`,
			"xpm:point:s/2", `{"id":"2","n":1}`), false},
		{"one more element", els([]string{"a", "b"}, "xpm:lane:s/a", `{"id":"a","name":"А"}`, "xpm:lane:s/b", `{"id":"b"}`,
			"xpm:point:s/1", `{"id":"1","n":1}`, "xpm:point:s/2", `{}`), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, base.Explains(tc.to))
		})
	}
}

// Перенос: удаления, добавления в порядке файла, изменения полей, перестановки дорожек сверху вниз по файлу.
func TestTransfer(t *testing.T) {
	t.Parallel()
	from := els([]string{"a", "b", "c"},
		"xpm:map:s", `{"name":"Карта","status":"draft"}`,
		"xpm:lane:s/a", `{"id":"a"}`, "xpm:lane:s/b", `{"id":"b"}`, "xpm:lane:s/c", `{"id":"c"}`,
		"xpm:point:s/1", `{"id":"1","name":"Прийти","note":"старое","lane":"a"}`,
		"xpm:point:s/2", `{"id":"2"}`)
	to := els([]string{"c", "n", "a"},
		"xpm:map:s", `{"name":"Карта","status":"draft"}`,
		"xpm:lane:s/c", `{"id":"c"}`, "xpm:lane:s/n", `{"id":"n"}`, "xpm:lane:s/a", `{"id":"a"}`,
		"xpm:point:s/3", `{"id":"3"}`,
		"xpm:point:s/1", `{"id":"1","lane":"c","name":"Прийти к врачу","role":"пациент"}`)

	got := xpm.Transfer("s", from, to)

	require.Equal(t, []xpm.Item{
		{Ref: "xpm:lane:s/b", Op: xpm.OpRemove, Before: raw(`{"id":"b"}`)},
		{Ref: "xpm:point:s/2", Op: xpm.OpRemove, Before: raw(`{"id":"2"}`)},
		{Ref: "xpm:lane:s/n", Op: xpm.OpAdd, After: raw(`{"id":"n"}`)},
		{Ref: "xpm:point:s/3", Op: xpm.OpAdd, After: raw(`{"id":"3"}`)},
		{Ref: "xpm:point:s/1", Field: "lane", Op: xpm.OpChange, Before: raw(`"a"`), After: raw(`"c"`)},
		{Ref: "xpm:point:s/1", Field: "name", Op: xpm.OpChange, Before: raw(`"Прийти"`), After: raw(`"Прийти к врачу"`)},
		{Ref: "xpm:point:s/1", Field: "role", Op: xpm.OpAdd, After: raw(`"пациент"`)},
		{Ref: "xpm:point:s/1", Field: "note", Op: xpm.OpRemove, Before: raw(`"старое"`)},
		{Ref: "xpm:lane:s/a", Op: xpm.OpMove, Before: raw(`null`), After: raw(`"n"`)},
	}, got)
	require.Empty(t, xpm.Transfer("s", to, to), "the journal explains the map — nothing to transfer")
}

// Перенос порядка дорожек — наименьшим числом перестановок: на месте — самая длинная общая подпоследовательность, из
// равных — где меньше новых дорожек, затем — где раньше стоят дорожки файла.
func TestTransfer_LaneOrder(t *testing.T) {
	t.Parallel()
	lane := func(ids ...string) xpm.Elements {
		pairs := []string{}
		for _, id := range ids {
			pairs = append(pairs, "xpm:lane:s/"+id, `{"id":"`+id+`"}`)
		}
		return els(ids, pairs...)
	}
	moves := func(from, to xpm.Elements) []xpm.Item {
		out := []xpm.Item{}
		for _, it := range xpm.Transfer("s", from, to) {
			if it.Op == xpm.OpMove {
				out = append(out, it)
			}
		}
		return out
	}
	move := func(id, before, after string) xpm.Item {
		return xpm.Item{Ref: "xpm:lane:s/" + id, Op: xpm.OpMove, Before: raw(before), After: raw(after)}
	}
	tests := []struct {
		name     string
		from, to xpm.Elements
		want     []xpm.Item
	}{
		{"same order", lane("a", "b", "c"), lane("a", "b", "c"), []xpm.Item{}},
		{"one up", lane("a", "b", "c"), lane("c", "a", "b"), []xpm.Item{move("c", `"b"`, `null`)}},
		{"swap keeps the lane earlier in the file", lane("a", "b"), lane("b", "a"), []xpm.Item{move("a", `null`, `"b"`)}},
		{
			"two moves, the rest stays", lane("a", "b", "c", "d"), lane("b", "d", "a", "c"),
			[]xpm.Item{move("a", `null`, `"d"`), move("c", `"b"`, `"a"`)},
		},
		{"a new lane moves, the old stay", lane("a"), lane("n", "a"), []xpm.Item{move("n", `"a"`, `null`)}},
		{"a new lane in the middle", lane("a", "b"), lane("a", "n", "b"), []xpm.Item{move("n", `"b"`, `"a"`)}},
		{"new lanes at the end stay", lane("a"), lane("a", "n", "m"), []xpm.Item{}},
		{"a removed lane does not move the rest", lane("a", "b", "c"), lane("a", "c"), []xpm.Item{}},
		{"a removed lane is not the neighbour of a move", lane("b", "a", "c"), lane("c", "a"), []xpm.Item{move("a", `null`, `"c"`)}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, moves(tc.from, tc.to))
		})
	}
}

// Значение элемента не объект — изменение элемента целиком.
func TestTransfer_NotAnObject(t *testing.T) {
	t.Parallel()
	from := els(nil, "xpm:point:s/1", `["a","b"]`)
	to := els(nil, "xpm:point:s/1", `["c","d"]`)

	require.Equal(t, []xpm.Item{{Ref: "xpm:point:s/1", Op: xpm.OpChange, Before: raw(`["a","b"]`), After: raw(`["c","d"]`)}},
		xpm.Transfer("s", from, to))
	require.Empty(t, xpm.Transfer("s", from, from), "the same value — nothing to transfer")
	broken := els(nil, "xpm:point:s/1", `{"name":}`)
	require.Equal(t, []xpm.Item{{Ref: "xpm:point:s/1", Op: xpm.OpChange, Before: raw(`{"name":}`), After: raw(`["c","d"]`)}},
		xpm.Transfer("s", broken, to), "a value not JSON — the whole element")
}
