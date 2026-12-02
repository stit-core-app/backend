// Package layeryaml — текст файлов слоя методов: один вид YAML на одно дерево, чтобы файл, который записало
// приложение, переживал круг «запись → разбор → запись» байт в байт. Порядок ключей задаёт дерево: его ставит кодек
// файла по схеме слоя.
package layeryaml

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// Width — ширина строки в символах: длинный текст переносится по словам, а {…} и […], которым не хватает строки,
// пишутся блоком.
const Width = 120

const (
	step = 2
	// maxDepth — глубже вложение файлов слоя не бывает; глубже — псевдоним сам на себя.
	maxDepth = 100
	// maxSize — предел текста файла: псевдонимы раскрываются, и тысячи ссылок на длинный текст не раздувают память.
	maxSize = 8 << 20
)

type printer struct {
	out   bytes.Buffer
	col   int
	depth int
	lines [][]byte
	err   error
}

// Marshal — текст документа doc: отступ 2, ширина Width, комментарии на своих местах, псевдонимы раскрыты. source —
// файл, из которого разобран doc: пустая строка перед ключом или пунктом списка переходит из него по номеру строки
// узла; у новых узлов номера нет, у nil — пустых строк нет.
func Marshal(doc *yaml.Node, source []byte) ([]byte, error) {
	p := &printer{lines: bytes.Split(source, []byte("\n"))}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, ErrUnsupported
	}
	p.comment(doc.HeadComment, 0)
	if len(doc.Content[0].Content) == 0 {
		p.write("{}")
		p.newline()
	}
	p.mapping(doc.Content[0], 0, false)
	if doc.FootComment != "" {
		p.newline()
		p.comment(doc.FootComment, 0)
	}
	if p.err != nil {
		return nil, p.err
	}
	return p.out.Bytes(), nil
}

// Items — текст пунктов списка с отступом indent — так их дописывают в конец списка файла.
func Items(items []*yaml.Node, indent int) ([]byte, error) {
	p := &printer{}
	p.sequence(&yaml.Node{Kind: yaml.SequenceNode, Content: items}, indent)
	if p.err != nil {
		return nil, p.err
	}
	return p.out.Bytes(), nil
}

func (p *printer) fail() {
	if p.err == nil {
		p.err = ErrUnsupported
	}
}

func (p *printer) write(s string) {
	if p.out.Len()+len(s) > maxSize {
		p.fail()
		return
	}
	p.out.WriteString(s)
	p.col += utf8.RuneCountInString(s)
}

func (p *printer) newline() {
	p.out.WriteByte('\n')
	p.col = 0
}

func (p *printer) indent(n int) { p.write(strings.Repeat(" ", n)) }

func (p *printer) comment(text string, indent int) {
	if text == "" {
		return
	}
	for _, line := range strings.Split(text, "\n") {
		if line != "" {
			p.indent(indent)
			p.write(line)
		}
		p.newline()
	}
}

func (p *printer) lineEnd(comments ...string) {
	for _, c := range comments {
		if c != "" {
			p.write(" " + c)
		}
	}
	p.newline()
}

// begin — начало строки ключа или пункта: пустая строка, если она была перед узлом в исходнике, и комментарии над ним.
func (p *printer) begin(n *yaml.Node, indent int, heads ...string) {
	if p.blankBefore(n) {
		p.newline()
	}
	for _, h := range append([]string{n.HeadComment}, heads...) {
		p.comment(h, indent)
	}
	p.indent(indent)
}

func (p *printer) blankBefore(n *yaml.Node) bool {
	first := n.Line
	if n.HeadComment != "" {
		first -= strings.Count(n.HeadComment, "\n") + 1
	}
	return p.out.Len() > 0 && first >= 2 && first-2 < len(p.lines) && len(bytes.TrimSpace(p.lines[first-2])) == 0
}

func (p *printer) enter() bool {
	p.depth++
	if p.depth > maxDepth {
		p.fail()
		return false
	}
	return true
}

func (p *printer) mapping(n *yaml.Node, indent int, inline bool) {
	if !p.enter() {
		return
	}
	defer func() { p.depth-- }()
	for i := 0; i+1 < len(n.Content) && p.err == nil; i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if !inline || i > 0 {
			p.begin(k, indent)
		}
		p.write(p.key(k, block) + ":")
		p.value(k, v, indent)
		p.comment(k.FootComment, indent)
		p.comment(v.FootComment, indent)
	}
}

func (p *printer) value(k, v *yaml.Node, indent int) {
	t := deref(v)
	flow, fits := p.flow(t)
	switch {
	case t.Kind == yaml.ScalarNode:
		p.scalar(t, indent+step, k.LineComment, v.LineComment)
	case fits:
		p.write(" " + flow)
		p.lineEnd(k.LineComment, v.LineComment)
	case t.Kind == yaml.MappingNode:
		p.lineEnd(k.LineComment, v.LineComment)
		p.mapping(t, indent+step, false)
	default:
		p.lineEnd(k.LineComment, v.LineComment)
		p.sequence(t, indent+step)
	}
}

func (p *printer) sequence(n *yaml.Node, indent int) {
	if !p.enter() {
		return
	}
	defer func() { p.depth-- }()
	for _, it := range n.Content {
		if p.err != nil {
			return
		}
		t := deref(it)
		flow, fits := p.flow(t)
		inline := t.Kind == yaml.MappingNode && !fits && it.LineComment == ""
		if inline {
			p.begin(it, indent, t.Content[0].HeadComment)
		} else {
			p.begin(it, indent)
		}
		p.write("-")
		switch {
		case t.Kind == yaml.ScalarNode:
			p.scalar(t, indent+step, it.LineComment)
		case fits:
			p.write(" " + flow)
			p.lineEnd(it.LineComment)
		case inline:
			p.write(" ")
			p.mapping(t, indent+step, true)
		case t.Kind == yaml.MappingNode:
			p.lineEnd(it.LineComment)
			p.mapping(t, indent+step, false)
		default:
			p.lineEnd(it.LineComment)
			p.sequence(t, indent+step)
		}
		p.comment(it.FootComment, indent)
	}
}

// flow — {…} или […] одной строкой и помещается ли она: пустая коллекция — всегда, остальные — когда в исходнике
// они были {…} или […], без комментариев внутри и в пределах Width.
func (p *printer) flow(n *yaml.Node) (string, bool) {
	if n.Kind != yaml.MappingNode && n.Kind != yaml.SequenceNode {
		return "", false
	}
	if len(n.Content) == 0 {
		return map[yaml.Kind]string{yaml.MappingNode: "{}", yaml.SequenceNode: "[]"}[n.Kind], true
	}
	if n.Style&yaml.FlowStyle == 0 || commented(n) {
		return "", false
	}
	text := p.flowText(n)
	return text, p.col+1+utf8.RuneCountInString(text) <= Width
}

func commented(n *yaml.Node) bool {
	for _, c := range n.Content {
		if c.HeadComment != "" || c.LineComment != "" || c.FootComment != "" || commented(c) {
			return true
		}
	}
	return false
}

func (p *printer) flowText(n *yaml.Node) string {
	n = deref(n)
	if !p.enter() {
		return ""
	}
	defer func() { p.depth-- }()
	parts := []string{}
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			parts = append(parts, p.key(n.Content[i], flow)+": "+p.flowText(n.Content[i+1]))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case yaml.SequenceNode:
		for _, it := range n.Content {
			parts = append(parts, p.flowText(it))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return p.inline(n, flow)
}

func (p *printer) key(k *yaml.Node, c context) string {
	k = deref(k)
	if k.Kind != yaml.ScalarNode || k.ShortTag() != "!!str" {
		p.fail()
		return ""
	}
	if c == block {
		c = key
	}
	return p.inline(k, c)
}

// inline — скаляр одной строкой: не строка — в своей записи, строка — без кавычек, если YAML прочтёт её той же
// строкой, иначе в двойных кавычках.
func (p *printer) inline(n *yaml.Node, c context) string {
	if n.ShortTag() != "!!str" {
		return p.canonical(n)
	}
	if !utf8.ValidString(n.Value) {
		p.fail()
		return ""
	}
	if plain(n.Value, c) {
		return n.Value
	}
	return quote(n.Value)
}

// scalar — значение после «ключ:» или «-»: строка, которой мала строка файла, — блоком >- с переносом по словам, с
// переводами строк — блоком |; content — отступ строк блока.
func (p *printer) scalar(n *yaml.Node, content int, comments ...string) {
	s := n.Value
	if n.ShortTag() != "!!str" || !utf8.ValidString(s) {
		p.write(" " + p.inline(n, block))
		p.lineEnd(comments...)
		return
	}
	if lines := p.kept(n, content); lines != nil {
		p.folded(lines, content, comments)
		return
	}
	lines := fold(s, content)
	switch {
	case plain(s, block) && p.col+1+utf8.RuneCountInString(s) <= Width:
		p.write(" " + s)
		p.lineEnd(comments...)
	case literal(s):
		chomp := "-"
		if strings.HasSuffix(s, "\n") {
			chomp = ""
		}
		p.write(" |" + chomp)
		p.lineEnd(comments...)
		for _, line := range strings.Split(strings.TrimSuffix(s, "\n"), "\n") {
			if line != "" {
				p.indent(content)
				p.write(line)
			}
			p.newline()
		}
	case len(lines) > 1:
		p.folded(lines, content, comments)
	default:
		p.write(" " + p.inline(n, block))
		p.lineEnd(comments...)
	}
}

func (p *printer) folded(lines []string, content int, comments []string) {
	p.write(" >-")
	p.lineEnd(comments...)
	for _, line := range lines {
		p.indent(content)
		p.write(line)
		p.newline()
	}
}

// kept — строки блока >- из исходника, если они дают то же значение и помещаются в Width с отступом indent: перенос,
// который сделал автор файла, остаётся.
func (p *printer) kept(n *yaml.Node, indent int) []string {
	if n.Style&yaml.FoldedStyle == 0 || n.Line < 1 {
		return nil
	}
	lines, depth := []string{}, 0
	for _, l := range p.lines[min(n.Line, len(p.lines)):] {
		text := strings.TrimLeft(string(l), " ")
		d := len(l) - len(text)
		if text == "" || d == 0 || depth > 0 && d != depth {
			break
		}
		depth = d
		if indent+utf8.RuneCountInString(text) > Width {
			return nil
		}
		lines = append(lines, text)
	}
	if len(lines) < 2 || strings.Join(lines, " ") != n.Value {
		return nil
	}
	return lines
}
