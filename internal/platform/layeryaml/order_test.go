package layeryaml_test

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"git.stit.tech/stit-core-app/backend/internal/platform/layeryaml"
)

type schema struct {
	ID    string              `yaml:"id"`
	Name  string              `yaml:"name"`
	Items []sub               `yaml:"items"`
	Tags  map[string][]string `yaml:"tags"`
	Ptr   *sub                `yaml:"ptr"`
	Text  oneOf               `yaml:"text,omitempty"`
	Any   yaml.Node           `yaml:"any"`
	Flags []flags             `yaml:"flags"`
	Raw   string
}

type sub struct {
	A string `yaml:"a"`
	B int    `yaml:"b"`
}

type flags struct {
	Ok  *bool `yaml:"ok"`
	Wip bool  `yaml:"wip"`
}

type oneOf struct{}

func (oneOf) ObjectType() reflect.Type { return reflect.TypeFor[sub]() }

func ordered(t *testing.T, src string) string {
	t.Helper()
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
	layeryaml.Order(&doc, reflect.TypeFor[schema]())
	out, err := layeryaml.Marshal(&doc, []byte(src))
	require.NoError(t, err)
	return string(out)
}

// Ключи — по порядку полей типа, чужие — следом в порядке файла, ключи отображения-map — в порядке файла; скаляр в
// поле-строке, в «строке или объекте» и ключ отображения-map — строкой, null и значения поля без типа — как есть;
// логическое YAML 1.1 без кавычек в логическом поле — логическим, в кавычках и в поле-строке — строкой.
func TestOrder(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, in, want string }{
		{
			"fields", "zzz: 1\nname: x\nptr: {b: 2, a: 3}\nid: 5\nyyy: 2\n",
			"id: \"5\"\nname: x\nptr: {a: \"3\", b: 2}\nzzz: 1\nyyy: 2\n",
		},
		{
			"lists and maps", "tags: {z: [1, x], 2: [y]}\nitems:\n  - b: 1\n    a: true\n",
			"items:\n  - a: \"true\"\n    b: 1\ntags: {z: [\"1\", x], \"2\": [y]}\n",
		},
		{"one of", "text: {b: 1, a: 2}\nname: null\nany: {b: 1, a: 2}\n", "name: null\ntext: {a: \"2\", b: 1}\nany: {b: 1, a: 2}\n"},
		{"one of text", "text: 7\n", "text: \"7\"\n"},
		{
			"yaml 1.1 booleans", "flags:\n  - {ok: yes, wip: Off}\n  - ok: \"yes\"\n    wip: NO\nname: yes\n",
			"name: \"yes\"\nflags:\n  - {ok: true, wip: false}\n  - ok: \"yes\"\n    wip: false\n",
		},
		{
			"merges", "any: [&x {a: 1, b: 2}, &y {c: 3}]\nptr:\n  <<: [*x, *y]\n  b: 9\n",
			"ptr:\n  a: \"1\"\n  b: 9\n  c: 3\nany: [{a: 1, b: 2}, {c: 3}]\n",
		},
		{"merged list", "any: [&x {a: [1, 2]}]\nptr: {<<: *x}\n", "ptr: {a: [1, 2]}\nany: [{a: [1, 2]}]\n"},
		{
			"nested merges", "any: [&x {a: 1}, &y {<<: *x, b: 2}, &z 5]\nptr: {<<: [*y, *z]}\n",
			"ptr: {a: \"1\", b: 2}\nany: [{a: 1}, {b: 2, a: 1}, 5]\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, ordered(t, tc.in))
		})
	}
}

// Слияние само в себя и дерево глубже предела не зацикливают Order.
func TestOrder_Cycles(t *testing.T) {
	t.Parallel()
	self := &yaml.Node{Kind: yaml.MappingNode}
	self.Content = []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!merge", Value: "<<"},
		{Kind: yaml.AliasNode, Alias: self},
		{Kind: yaml.ScalarNode, Value: "a"},
		{Kind: yaml.ScalarNode, Value: "1"},
	}
	tree := doc(nested(yaml.MappingNode, 0, 150))

	layeryaml.Order(doc(self), reflect.TypeFor[schema]())
	layeryaml.Order(tree, reflect.TypeFor[schema]())

	require.Len(t, self.Content, 2, "the self merge is dropped, own keys stay")
	_, err := layeryaml.Marshal(tree, nil)
	require.ErrorIs(t, err, layeryaml.ErrUnsupported)
}

// Format — разбор, порядок схемы и запись; не YAML — ErrUnsupported.
func TestFormat(t *testing.T) {
	t.Parallel()

	got, err := layeryaml.Format([]byte("name: x\nid: 1\n"), reflect.TypeFor[schema]())

	require.NoError(t, err)
	require.Equal(t, "id: \"1\"\nname: x\n", string(got))
	_, err = layeryaml.Format([]byte("a: [b\n"), reflect.TypeFor[schema]())
	require.ErrorIs(t, err, layeryaml.ErrUnsupported)
}
