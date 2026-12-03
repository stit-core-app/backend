// Package findingsfile — файл находок карты map.findings.yaml: строгий разбор по схеме общего контекста
// context.schema.json — лишний ключ на любой глубине, чужой тип и не тот вид файла не проходят — и запись в виде
// писателя файлов слоя; прогон аудита в форме run.json помощника слияния. Значения полей проверяет домен.
package findingsfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"

	"go.yaml.in/yaml/v3"

	"git.stit.tech/stit-core-app/backend/internal/domain/finding"
	"git.stit.tech/stit-core-app/backend/internal/platform/layeryaml"
)

type Codec struct{}

func New() finding.FindingsCodec { return Codec{} }

func (Codec) Parse(data []byte) (finding.Document, error) {
	var f file
	if err := strict(data, &f); err != nil {
		return finding.Document{}, fmt.Errorf("%w: %w", finding.ErrInvalidFile, err)
	}
	switch {
	case f.Context == nil || f.Map == nil || f.Findings == nil:
		return finding.Document{}, fmt.Errorf("%w: no context, map or findings", finding.ErrInvalidFile)
	case *f.Context != finding.FormatVersion:
		return finding.Document{}, fmt.Errorf("%w: context %d in the file, the application knows %d",
			finding.ErrFormatVersionMismatch, *f.Context, finding.FormatVersion)
	}
	doc := finding.Document{MapRef: *f.Map, Findings: make([]finding.Finding, 0, len(*f.Findings))}
	for _, r := range *f.Findings {
		x := finding.Finding{
			Key: finding.Key{Code: r.Code, Ref: r.Ref, Field: r.Field}, Audit: r.Audit, Lens: r.Lens, Severity: r.Severity,
			Title: r.Title, Risk: r.Risk, Suggestion: r.Suggestion, Evidence: r.Evidence, At: r.At, State: r.State,
		}
		if r.Decided != nil {
			x.Decided = &finding.Decision{By: r.Decided.By, At: r.Decided.At, Why: r.Decided.Why}
		}
		doc.Findings = append(doc.Findings, x)
	}
	return doc, nil
}

func (Codec) Encode(mapRef string, findings []finding.Finding) ([]byte, error) {
	items := &yaml.Node{Kind: yaml.SequenceNode}
	for _, f := range findings {
		n := mapping("ref", str(f.Ref))
		if f.Field != "" {
			n.Content = append(n.Content, str("field"), str(f.Field))
		}
		n.Content = append(n.Content, str("audit"), str(f.Audit), str("lens"), str(f.Lens), str("code"), str(f.Code),
			str("severity"), str(f.Severity), str("title"), str(f.Title), str("risk"), str(f.Risk),
			str("suggestion"), str(f.Suggestion), str("evidence"), str(f.Evidence), str("at"), str(f.At),
			str("state"), str(f.State))
		if d := f.Decided; d != nil {
			decided := mapping("by", str(d.By), "at", str(d.At))
			if d.Why != "" {
				decided.Content = append(decided.Content, str("why"), str(d.Why))
			}
			n.Content = append(n.Content, str("decided"), decided)
		}
		items.Content = append(items.Content, n)
	}
	return layeryaml.Marshal(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{mapping(
		"context", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(finding.FormatVersion)},
		"map", str(mapRef), "findings", items,
	)}}, nil)
}

func (Codec) EncodeRun(in finding.RunInput) ([]byte, error) {
	f := runFile{Audit: in.Audit, Lenses: in.Lenses, Findings: make([]runRecord, len(in.Findings))}
	if in.Refs != nil {
		f.Refs = &in.Refs
	}
	for i, x := range in.Findings {
		f.Findings[i] = runRecord{
			Ref: x.Ref, Field: x.Field, Audit: in.Audit, Lens: x.Lens, Code: x.Code, Severity: x.Severity, Title: x.Title,
			Risk: x.Risk, Suggestion: x.Suggestion, Evidence: x.Evidence, At: in.At,
		}
	}
	return json.Marshal(f)
}

// runFile — прогон аудита для помощника слияния: refs нет — прогон по всей карте.
type runFile struct {
	Audit    string      `json:"audit"`
	Lenses   []string    `json:"lenses"`
	Refs     *[]string   `json:"refs,omitempty"`
	Findings []runRecord `json:"findings"`
}

type runRecord struct {
	Ref        string `json:"ref"`
	Field      string `json:"field,omitempty"`
	Audit      string `json:"audit"`
	Lens       string `json:"lens"`
	Code       string `json:"code"`
	Severity   string `json:"severity"`
	Title      string `json:"title"`
	Risk       string `json:"risk"`
	Suggestion string `json:"suggestion"`
	Evidence   string `json:"evidence"`
	At         string `json:"at"`
}

// strict — один документ YAML в v без лишних ключей на любой глубине.
func strict(data []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		return err
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return errors.New("more than one YAML document")
	}
	return nil
}

// file — файл находок: из списков общего контекста у него только findings.
type file struct {
	Context  *int      `yaml:"context"`
	Map      *string   `yaml:"map"`
	Findings *[]record `yaml:"findings"`
}

type record struct {
	Ref        string    `yaml:"ref"`
	Field      string    `yaml:"field"`
	Audit      string    `yaml:"audit"`
	Lens       string    `yaml:"lens"`
	Code       string    `yaml:"code"`
	Severity   string    `yaml:"severity"`
	Title      string    `yaml:"title"`
	Risk       string    `yaml:"risk"`
	Suggestion string    `yaml:"suggestion"`
	Evidence   string    `yaml:"evidence"`
	At         string    `yaml:"at"`
	State      string    `yaml:"state"`
	Decided    *decision `yaml:"decided"`
}

type decision struct {
	By  string `yaml:"by"`
	At  string `yaml:"at"`
	Why string `yaml:"why"`
}

// mapping — отображение из пар «ключ, узел» по порядку.
func mapping(pairs ...any) *yaml.Node {
	n := &yaml.Node{Kind: yaml.MappingNode}
	for i := 0; i+1 < len(pairs); i += 2 {
		n.Content = append(n.Content, str(pairs[i].(string)), pairs[i+1].(*yaml.Node))
	}
	return n
}

func str(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}
