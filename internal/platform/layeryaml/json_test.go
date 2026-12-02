package layeryaml_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"git.stit.tech/stit-core-app/backend/internal/platform/layeryaml"
)

func value(t *testing.T, src string) *yaml.Node {
	t.Helper()
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
	return doc.Content[0]
}

// Значение — JSON с ключами в порядке дерева: дата — строкой, как в файле, слияние раскрыто, псевдонимы — значением.
func TestJSON(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, in, want string }{
		{
			"values", "{z: 1, b: [x, true, null, 1.5, 2026-11-24, \"q\\\"\\\\\\u0001<я>\"], a: {}}",
			`{"z":1,"b":["x",true,null,1.5,"2026-11-24","q\"\\\u0001<я>"],"a":{}}`,
		},
		{"merge and alias", "[&x {a: 1}, {<<: *x, b: 2}, *x]", `[{"a":1},{"b":2,"a":1},{"a":1}]`},
		{"alias key", "[&k a, {*k : 1}]", `["a",{"a":1}]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := layeryaml.JSON(value(t, tc.in))

			require.NoError(t, err)
			require.JSONEq(t, tc.want, string(got))
			require.Equal(t, tc.want, string(got), "keys keep the order of the tree")
		})
	}
}

// Чего нет в JSON: ключ-коллекция, свой тег, логическое, целое и дробное, которых не прочесть, NaN и бесконечность,
// текст не в UTF-8, документ, вложение и размер больше предела.
func TestJSON_Unsupported(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"{[a]: 1}", "{a: !foo b}", "[!foo b]", "!!bool maybe", "!!int 99999999999999999999", "!!float abc", ".nan", ".inf",
	} {
		_, err := layeryaml.JSON(value(t, src))
		require.ErrorIs(t, err, layeryaml.ErrUnsupported, src)
	}
	bad := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "\xff"}
	for _, n := range []*yaml.Node{
		bad,
		{Kind: yaml.MappingNode, Content: []*yaml.Node{bad, {Kind: yaml.ScalarNode, Value: "1"}}},
		{Kind: yaml.DocumentNode},
		nested(yaml.SequenceNode, 0, 150),
		{Kind: yaml.SequenceNode, Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: strings.Repeat("x", 9<<20)}, {Kind: yaml.ScalarNode, Value: "1"},
		}},
	} {
		_, err := layeryaml.JSON(n)
		require.ErrorIs(t, err, layeryaml.ErrUnsupported)
	}
}

// Узел из JSON — без строк исходника и стиля скаляров: так писатель сам решает вид, а {…} и […] — пока помещаются.
// Не JSON, повтор ключа и текст не в UTF-8 (encoding/json молча заменил бы его) — отказ.
func TestFromJSON(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("я", 120)
	n, err := layeryaml.FromJSON([]byte("{\n\"id\": \"1\",\n\"name\": \"Запись\",\n\"refs\": [{\"ref\": \"x\"}],\n\"note\": \"" + long + "\"\n}"))

	require.NoError(t, err)
	out, err := layeryaml.Marshal(doc(n), []byte("\n\n\n\n\n\n\n"))
	require.NoError(t, err)
	require.Equal(t, "a:\n  id: \"1\"\n  name: Запись\n  refs: [{ref: x}]\n  note: "+long+"\n", string(out))
	list, err := layeryaml.FromJSON([]byte(`["` + long + `","y"]`))
	require.NoError(t, err)
	out, err = layeryaml.Marshal(doc(list), []byte("\n\n\n\n\n\n\n"))
	require.NoError(t, err)
	require.Equal(t, "a:\n  - "+long+"\n  - y\n", string(out), "no blank lines of the source: the nodes have no source lines")
	for _, bad := range []string{`{"a":`, `{"a":1,"a":2}`, `[{"a":1,"a":2}]`, "\"\xff\""} {
		_, err := layeryaml.FromJSON([]byte(bad))
		require.ErrorIs(t, err, layeryaml.ErrUnsupported, bad)
	}
}

// Строки, которые YAML читает не так, как JSON: NEL, LS и PS с пробелами вокруг, DEL, C1, BOM, U+FFFE и U+FFFF, сырыми
// в строке JSON, и пара суррогатов в \u (эмодзи от json.dumps клиента на Python). Значение из JSON — то же значение,
// в YAML писателя и назад, а JSON значения пишет такие знаки через \u: его снова прочтёт и JSON, и YAML.
func TestFromJSON_Strings(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, in, want, back string }{
		{"nel", "\"a\u0085b\"", "a\u0085b", `"a\u0085b"`},
		{"line and paragraph separators", "\"x \u2028 y \u2029 z\"", "x \u2028 y \u2029 z", `"x \u2028 y \u2029 z"`},
		{"del, c1 and bom", "\"\u007f\u0080\u009f\ufeff\"", "\u007f\u0080\u009f\ufeff", `"\u007f\u0080\u009f\ufeff"`},
		{"noncharacters", "\"\ufffe\uffff\"", "\ufffe\uffff", `"\ufffe\uffff"`},
		{"surrogate pair", `"\ud83d\ude00"`, "\U0001f600", "\"\U0001f600\""},
		{"numbers keep their type", `[1, -0, 1.5, 1e3, 2E-2, true, false, null]`, "", `[1,0,1.5,1000,0.02,true,false,null]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			n, err := layeryaml.FromJSON([]byte(tc.in))

			require.NoError(t, err)
			if tc.want != "" {
				require.Equal(t, tc.want, n.Value)
			}
			out, err := layeryaml.Marshal(doc(n), nil)
			require.NoError(t, err)
			var file yaml.Node
			require.NoError(t, yaml.Unmarshal(out, &file), "written:\n%s", out)
			got, err := layeryaml.JSON(file.Content[0].Content[1])
			require.NoError(t, err)
			require.Equal(t, tc.back, string(got), "written:\n%s", out)
			again, err := layeryaml.FromJSON(got)
			require.NoError(t, err)
			require.Equal(t, n.Value, again.Value, "the JSON of the value reads back the same")
		})
	}
}
