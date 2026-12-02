package layeryaml_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"git.stit.tech/stit-core-app/backend/internal/platform/layeryaml"
)

func marshal(t *testing.T, src string) (string, error) {
	t.Helper()
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
	out, err := layeryaml.Marshal(&doc, []byte(src))
	return string(out), err
}

// canon — файл в виде писателя: шапка, комментарии, пустая строка между пунктами, перенос автора в блоке >-, блоки
// | и |-, строки в кавычках там, где YAML прочёл бы их не строкой, {…} и […] в пределах строки.
const canon = `# Шапка файла.

xpm: 4
map:
  name: Запись к врачу # имя
  id: "1"
  at: "2026-11-24"
  flag: true
  none: null
  count: 7
  ratio: 1.5
  date: 2026-11-24
  word: "yes"
  text: >-
    Первая строка длинного текста, который не помещается в строку файла шириной сто двадцать знаков, и
    вторая строка
  note: |-
    строка один

    строка три
  tail: |
    с переводом в конце
  empty: ""
  quoted: "a: b"
  tab: "a\tb"
  list: [a, b]
  objects:
    - {text: вход, nature: данные}
    - plain
    -
      - nested
  # над ключом
  refs:
    - ref: x

    - ref: y
      claim: {state: допущение, at: "2026-11-24"}
lanes: []
links: {}
`

// Файл в виде писателя переживает круг байт в байт.
func TestMarshal_Canon(t *testing.T) {
	t.Parallel()

	got, err := marshal(t, canon)

	require.NoError(t, err)
	require.Equal(t, canon, got)
}

// Другой вид того же — в вид писателя: кавычки — только где нужны, числа и логические — в своей записи, {…}, которой
// мала строка, — блоком, длинный текст — блоком >- по словам, псевдонимы раскрыты, комментарии — на местах.
func TestMarshal_Rewrites(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("слово ", 30) + "конец"
	cases := []struct{ name, in, want string }{
		{"quotes", "a: 'один'\nb: \"два\"\nc: 'a, b'\n", "a: один\nb: два\nc: a, b\n"},
		{
			"numbers", "a: 0x1F\nb: True\nc: ~\nd:\ne: 1e3\nf: .inf\ng: -.inf\nh: .nan\nj: 1e21\n",
			"a: 31\nb: true\nc: null\nd: null\ne: 1000.0\nf: .inf\ng: -.inf\nh: .nan\nj: 1e+21\n",
		},
		{"yaml 1.1", "a: \"on\"\nb: \"1:30\"\nc: \"010\"\nd: \"=\"\ne: \"<<\"\n", "a: \"on\"\nb: \"1:30\"\nc: \"010\"\nd: \"=\"\ne: \"<<\"\n"},
		{"indicators", "a: \"-x\"\nb: \"@x\"\nc: \"x #y\"\nd: \"x:\"\n", "a: \"-x\"\nb: \"@x\"\nc: \"x #y\"\nd: \"x:\"\n"},
		{"flow quoting", "a: [\"x, y\", \"z?\", \"[q]\", \"a: b\", k]\n", "a: [\"x, y\", \"z?\", \"[q]\", \"a: b\", k]\n"},
		{"escapes", "a: \"q\\\"b\\\\c\\u0001\\u2028\\n\"\n", "a: \"q\\\"b\\\\c\\u0001\\u2028\\n\"\n"},
		{"long text", "a: " + long + "\n", "a: >-\n  " + strings.TrimSuffix(strings.Repeat("слово ", 19), " ") +
			"\n  " + strings.Repeat("слово ", 11) + "конец\n"},
		{"long word", "a: " + strings.Repeat("я", 130) + "\n", "a: " + strings.Repeat("я", 130) + "\n"},
		{"long quoted", "a: \" " + long + "\"\n", "a: \" " + long + "\"\n"},
		{"lines with trailing space", "a: \"x \\ny\"\n", "a: \"x \\ny\"\n"},
		{"newline only", "a: \"\\n\"\nb:\n  - \"\\n\"\nc: |+\n\nd: 1\n", "a: \"\\n\"\nb:\n  - \"\\n\"\nc: \"\\n\"\n\nd: 1\n"},
		{"flow too long", "a: {t: " + long + ", n: 1}\n", "a:\n  t: >-\n    " +
			strings.TrimSuffix(strings.Repeat("слово ", 19), " ") + "\n    " + strings.Repeat("слово ", 11) +
			"конец\n  n: 1\n"},
		{"flow with comment", "a: [x, # c\n  y]\n", "a:\n  - x # c\n  - y\n"},
		{"aliases", "a: &x {b: 1}\nc: *x\nd: [*x]\n", "a: {b: 1}\nc: {b: 1}\nd: [{b: 1}]\n"},
		{"key comment", "a: # c\n  b: 1\n", "a: # c\n  b: 1\n"},
		{"item comment", "a:\n  - # c\n    b: 1\n", "a:\n  # c\n  - b: 1\n"},
		{"first key comment", "a:\n  -\n    # c\n    b: 1\n", "a:\n  # c\n  - b: 1\n"},
		{"foot comments", "a:\n  - x\n  # after x\nb: 1\n# end of b\n\n# end\n", "a:\n  - x\n  # after x\nb: 1\n# end of b\n\n# end\n"},
		{"quoted key", "\"a: b\": 1\n\"1\": 2\n", "\"a: b\": 1\n\"1\": 2\n"},
		{"block in sequence", "a:\n  - " + long + "\n", "a:\n  - >-\n    " + strings.TrimSuffix(strings.Repeat("слово ", 19), " ") +
			"\n    " + strings.Repeat("слово ", 11) + "конец\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := marshal(t, tc.in)

			require.NoError(t, err)
			require.Equal(t, tc.want, got)
			again, err := marshal(t, got)
			require.NoError(t, err)
			require.Equal(t, got, again, "the written file is written the same")
		})
	}
}

// Перенос — только на одиночном пробеле: двойной пробел остаётся внутри строки блока >-. Пункт-отображение с
// комментарием в строке «-» пишется с новой строки.
func TestMarshal_Shapes(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("я", 112) + " два  пробела конец"

	got, err := layeryaml.Marshal(doc(&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: text}), nil)

	require.NoError(t, err)
	require.Contains(t, string(got), ">-\n")
	require.Contains(t, string(got), "два  пробела")
	var back struct{ A string }
	require.NoError(t, yaml.Unmarshal(got, &back))
	require.Equal(t, text, back.A)
	item := &yaml.Node{Kind: yaml.MappingNode, LineComment: "# c", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Value: "b"}, {Kind: yaml.ScalarNode, Value: "1"},
	}}
	got, err = layeryaml.Marshal(doc(&yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{item}}), nil)
	require.NoError(t, err)
	require.Equal(t, "a:\n  - # c\n    b: 1\n", string(got))
}

// Перенос автора в блоке >- остаётся, пока его строки дают то же значение и помещаются в строку на новом месте.
func TestMarshal_KeptLines(t *testing.T) {
	t.Parallel()
	line := strings.Repeat("ю", 117)
	src := "a: >-\n  " + line + "\n  хвост\n"
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
	value := doc.Content[0].Content[1]

	kept, err := layeryaml.Marshal(&doc, []byte(src))
	require.NoError(t, err)
	require.Equal(t, src, string(kept))

	deeper := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Value: "x"}, {Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: "a"}, value}},
	}}}}
	moved, err := layeryaml.Marshal(deeper, []byte(src))
	require.NoError(t, err)
	require.Equal(t, "x:\n  a: >-\n    "+line+"\n    хвост\n", string(moved), "the author line does not fit — one word per line by width")

	for _, other := range []string{
		"a: >-\n  один\n   два\n", "a: >-\n  один\n\n  два\n", "a: >-\n  одно\n", "a: >-\n  один\n  два\n   три\n",
	} {
		require.NoError(t, yaml.Unmarshal([]byte(other), &doc))
		out, err := layeryaml.Marshal(&doc, []byte(other))
		require.NoError(t, err)
		require.NotContains(t, string(out), ">-", "lines that do not give the value back by plain folding are not kept: %q", other)
	}
}

// Файлы слоя не пишут: корень не отображение, слияние, ключ-коллекция, свой тег, логическое или дробное, которых YAML
// не читает, текст не в UTF-8, вложение глубже предела, текст больше предела.
func TestMarshal_Unsupported(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"- a\n", "a: &x {b: 1}\nc:\n  <<: *x\n", "? [a]\n: b\n", "a: !foo b\n", "a: !!bool maybe\n", "a: !!float abc\n",
		"a: [!foo b]\n", "a: {? [x]: y}\n", "a: !!int 99999999999999999999\n",
	} {
		_, err := marshal(t, src)
		require.ErrorIs(t, err, layeryaml.ErrUnsupported, src)
	}
	bad := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "\xff"}
	for _, value := range []*yaml.Node{bad, {Kind: yaml.SequenceNode, Style: yaml.FlowStyle, Content: []*yaml.Node{bad}}} {
		_, err := layeryaml.Marshal(doc(value), nil)
		require.ErrorIs(t, err, layeryaml.ErrUnsupported)
	}
	for _, kind := range []yaml.Kind{yaml.MappingNode, yaml.SequenceNode} {
		_, err := layeryaml.Marshal(doc(nested(kind, 0, 150)), nil)
		require.ErrorIs(t, err, layeryaml.ErrUnsupported, "nesting deeper than the limit")
		_, err = layeryaml.Marshal(doc(nested(kind, yaml.FlowStyle, 150)), nil)
		require.ErrorIs(t, err, layeryaml.ErrUnsupported, "flow nesting deeper than the limit")
	}
	big := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: strings.Repeat("x", 9<<20)}
	_, err := layeryaml.Marshal(doc(&yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{big, big}}), nil)
	require.ErrorIs(t, err, layeryaml.ErrUnsupported, "text above the limit")
	_, err = layeryaml.Marshal(&yaml.Node{Kind: yaml.DocumentNode}, nil)
	require.ErrorIs(t, err, layeryaml.ErrUnsupported)
}

func doc(value *yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Value: "a"}, value,
	}}}}
}

func nested(kind yaml.Kind, style yaml.Style, depth int) *yaml.Node {
	n := &yaml.Node{Kind: yaml.ScalarNode, Value: "x"}
	for range depth {
		if kind == yaml.MappingNode {
			n = &yaml.Node{Kind: kind, Style: style, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: "k"}, n}}
			continue
		}
		n = &yaml.Node{Kind: kind, Style: style, Content: []*yaml.Node{n}}
	}
	return n
}

// Items — пункты списка с заданным отступом, без пустых строк исходника.
func TestItems(t *testing.T) {
	t.Parallel()
	var list yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("- n: 1\n\n- n: 2\n  at: \"2026-11-24\"\n"), &list))

	got, err := layeryaml.Items(list.Content[0].Content, 2)

	require.NoError(t, err)
	require.Equal(t, "  - n: 1\n  - n: 2\n    at: \"2026-11-24\"\n", string(got))
	_, err = layeryaml.Items([]*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!foo", Value: "x"}}, 2)
	require.ErrorIs(t, err, layeryaml.ErrUnsupported)
}
