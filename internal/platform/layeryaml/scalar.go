package layeryaml

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// context — где стоит скаляр: значение блока, ключ блока или внутри {…} и […].
type context int

const (
	block context = iota
	key
	flow
)

// probe — строка, в которой YAML должен прочесть скаляр без кавычек им самим: text с %[1]s на месте скаляра и
// скаляры, которые из неё читаются по порядку, «%» — сам скаляр.
type probe struct {
	text   string
	leaves []string
}

var probes = map[context][]probe{
	block: {{"k: %[1]s", []string{"k", "%"}}, {"- %[1]s", []string{"%"}}},
	key:   {{"%[1]s: v", []string{"%", "v"}}},
	flow:  {{"[%[1]s]", []string{"%"}}, {"{%[1]s: %[1]s}", []string{"%", "%"}}},
}

// yaml11 — скаляры, которые YAML 1.1 утилиты слоя (PyYAML) читает не строкой: логические, числа, null, даты, «<<» и
// «=». Без кавычек их пишут, только если и разбор приложения, и утилита читают их одинаково.
var yaml11 = regexp.MustCompile(`^(?:yes|Yes|YES|no|No|NO|true|True|TRUE|false|False|FALSE|on|On|ON|off|Off|OFF` +
	`|[-+]?[0-9][0-9_]*\.[0-9_]*(?:[eE][-+][0-9]+)?|\.[0-9][0-9_]*(?:[eE][-+][0-9]+)?` +
	`|[-+]?[0-9][0-9_]*(?::[0-5]?[0-9])+\.[0-9_]*|[-+]?\.(?:inf|Inf|INF)|\.(?:nan|NaN|NAN)` +
	`|[-+]?0b[0-1_]+|[-+]?0[0-7_]+|[-+]?(?:0|[1-9][0-9_]*)|[-+]?0x[0-9a-fA-F_]+|[-+]?[1-9][0-9_]*(?::[0-5]?[0-9])+` +
	`|<<|~|null|Null|NULL|=` +
	`|[0-9]{4}-[0-9]{2}-[0-9]{2}` +
	`|[0-9]{4}-[0-9]{1,2}-[0-9]{1,2}(?:[Tt]|[ \t]+)[0-9]{1,2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]*)?` +
	`(?:[ \t]*(?:Z|[-+][0-9]{1,2}(?::[0-9]{2})?))?)$`)

// plain — s можно писать без кавычек. Пробы читает тот же разбор YAML, что и файлы, — так правила записи не
// расходятся с правилами чтения, и «?», «,» и скобки внутри {…} и […] он, как и утилита слоя (PyYAML), не пускает;
// строже утилита в другом: первый знак — не индикатор, и s не из yaml11.
func plain(s string, c context) bool {
	if s == "" || strings.Trim(s, " ") != s || !raw(s, false) || strings.ContainsRune("-?:,[]{}#&*!|>'\"%@`", rune(s[0])) ||
		yaml11.MatchString(s) {
		return false
	}
	for _, pr := range probes[c] {
		var doc yaml.Node
		if yaml.Unmarshal([]byte(fmt.Sprintf(pr.text, s)), &doc) != nil ||
			!slices.EqualFunc(leaves(&doc), pr.leaves, func(n *yaml.Node, want string) bool {
				if want == "%" {
					want = s
				}
				return n.Value == want && n.ShortTag() == "!!str"
			}) {
			return false
		}
	}
	return true
}

func leaves(n *yaml.Node) []*yaml.Node {
	if n.Kind == yaml.ScalarNode {
		return []*yaml.Node{n}
	}
	out := []*yaml.Node{}
	for _, c := range n.Content {
		out = append(out, leaves(c)...)
	}
	return out
}

// raw — все символы s пишутся как есть: печатные по YAML, кроме табуляции и разрывов строк, которые YAML читает
// по-своему; newlines — перевод строки тоже как есть.
func raw(s string, newlines bool) bool {
	for _, r := range s {
		if (r != '\n' || !newlines) && escaped(r) {
			return false
		}
	}
	return true
}

func escaped(r rune) bool {
	return r < 0x20 || r == 0x7f || r >= 0x80 && r < 0xa0 || r == 0x2028 || r == 0x2029 || r == 0xfeff ||
		r >= 0xd800 && r < 0xe000 || r == 0xfffe || r == 0xffff
}

// quote — строка в двойных кавычках, непечатные — escape-последовательностями.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case escaped(r):
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// fold — строки блока >-: перенос только на одиночном пробеле между словами, жадно по ширине Width при отступе
// indent. Строка, которую блок >- не передаёт, — одной строкой.
func fold(s string, indent int) []string {
	if s == "" || strings.Trim(s, " ") != s || !raw(s, false) {
		return []string{s}
	}
	words := strings.Split(s, " ")
	segments, cur := []string{}, words[0]
	for i := 1; i < len(words); i++ {
		if words[i] != "" && words[i-1] != "" {
			segments = append(segments, cur)
			cur = words[i]
			continue
		}
		cur += " " + words[i]
	}
	lines := []string{}
	for _, seg := range append(segments, cur) {
		last := len(lines) - 1
		if last >= 0 && indent+utf8.RuneCountInString(lines[last])+1+utf8.RuneCountInString(seg) <= Width {
			lines[last] += " " + seg
			continue
		}
		lines = append(lines, seg)
	}
	return lines
}

// literal — строку с переводами строк передаёт блок |: первая строка не пустая и без пробела в начале, у строк нет
// пробелов в конце, в конце — не больше одного перевода строки. Строку из одного перевода строки блок | не передаёт:
// у блока нет первой строки.
func literal(s string) bool {
	body := strings.TrimSuffix(s, "\n")
	if !strings.Contains(s, "\n") || !raw(s, true) || body == "" || body[0] == ' ' || body[0] == '\n' ||
		strings.HasSuffix(body, "\n") {
		return false
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasSuffix(line, " ") {
			return false
		}
	}
	return true
}

// canonical — запись скаляра не строки: целое — десятичным, логическое и null — словами YAML, дробное — так, чтобы
// YAML прочёл его дробным.
func (p *printer) canonical(n *yaml.Node) string {
	switch n.ShortTag() {
	case "!!int":
		var i int64
		if n.Decode(&i) != nil {
			p.fail()
		}
		return strconv.FormatInt(i, 10)
	case "!!bool":
		var b bool
		if n.Decode(&b) != nil {
			p.fail()
		}
		return strconv.FormatBool(b)
	case "!!null":
		return "null"
	case "!!float":
		var f float64
		if n.Decode(&f) != nil {
			p.fail()
		}
		return floatText(f)
	case "!!timestamp":
		return n.Value
	}
	p.fail()
	return ""
}

func floatText(f float64) string {
	switch {
	case math.IsNaN(f):
		return ".nan"
	case math.IsInf(f, 1):
		return ".inf"
	case math.IsInf(f, -1):
		return "-.inf"
	}
	s := strconv.FormatFloat(f, 'g', -1, 64)
	if !strings.ContainsAny(s, ".e") {
		s += ".0"
	}
	return s
}
