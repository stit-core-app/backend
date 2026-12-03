// Package commentsfile — файл комментариев карты map.comments.yaml: строгий разбор по схеме общего контекста
// context.schema.json — лишний ключ на любой глубине, чужой тип и не тот вид файла не проходят. Значения веток
// проверяет домен, календарь — утилита слоя.
package commentsfile

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"

	"go.yaml.in/yaml/v3"

	"git.stit.tech/stit-core-app/backend/internal/domain/comment"
	"git.stit.tech/stit-core-app/backend/internal/platform/layeryaml"
)

type Codec struct{}

func New() comment.ThreadsCodec { return Codec{} }

func (Codec) Parse(data []byte) (comment.Document, error) {
	var f file
	if err := strict(data, &f); err != nil {
		return comment.Document{}, fmt.Errorf("%w: %w", comment.ErrInvalidThread, err)
	}
	switch {
	case f.Context == nil || f.Map == nil || f.Comments == nil:
		return comment.Document{}, fmt.Errorf("%w: no context, map or comments", comment.ErrInvalidThread)
	case *f.Context != comment.FormatVersion:
		return comment.Document{}, fmt.Errorf("%w: context %d in the file, the application knows %d",
			comment.ErrFormatVersionMismatch, *f.Context, comment.FormatVersion)
	}
	doc := comment.Document{MapRef: *f.Map, Threads: make([]comment.Record, 0, len(*f.Comments))}
	for _, c := range *f.Comments {
		r := comment.Record{N: c.ID, Ref: c.Ref, Field: c.Field, State: c.State, Posts: make([]comment.Post, len(c.Posts))}
		for i, p := range c.Posts {
			r.Posts[i] = comment.Post{By: p.By, At: p.At, Text: p.Text}
		}
		if c.Resolved != nil {
			r.Resolved = &comment.Stamp{By: c.Resolved.By, At: c.Resolved.At}
		}
		doc.Threads = append(doc.Threads, r)
	}
	return doc, nil
}

// Format — файл комментариев в виде писателя файлов слоя: ключи по порядку схемы, ветки и записи — блоком, время —
// строкой в кавычках.
func (Codec) Format(doc comment.Document) ([]byte, error) {
	threads := make([]*yaml.Node, 0, len(doc.Threads))
	for _, r := range doc.Threads {
		threads = append(threads, threadNode(r))
	}
	out, err := layeryaml.Marshal(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{mapping(
		"context", scalar("!!int", strconv.Itoa(comment.FormatVersion)), "map", scalar("!!str", doc.MapRef),
		"comments", &yaml.Node{Kind: yaml.SequenceNode, Content: threads},
	)}}, nil)
	if err != nil {
		return nil, fmt.Errorf("comments file: %w", err)
	}
	return out, nil
}

// threadNode — ветка файла: id, ref, field, state, resolved и posts по порядку схемы; поля и отметки нет — нет ключа.
func threadNode(r comment.Record) *yaml.Node {
	n := mapping("id", scalar("!!int", strconv.Itoa(r.N)), "ref", scalar("!!str", r.Ref))
	if r.Field != "" {
		n.Content = append(n.Content, scalar("!!str", "field"), scalar("!!str", r.Field))
	}
	n.Content = append(n.Content, scalar("!!str", "state"), scalar("!!str", r.State))
	if r.Resolved != nil {
		n.Content = append(n.Content, scalar("!!str", "resolved"),
			mapping("by", scalar("!!str", r.Resolved.By), "at", scalar("!!str", r.Resolved.At)))
	}
	posts := &yaml.Node{Kind: yaml.SequenceNode}
	for _, p := range r.Posts {
		posts.Content = append(posts.Content,
			mapping("by", scalar("!!str", p.By), "at", scalar("!!str", p.At), "text", scalar("!!str", p.Text)))
	}
	n.Content = append(n.Content, scalar("!!str", "posts"), posts)
	return n
}

// mapping — отображение из пар «ключ, узел» по порядку.
func mapping(pairs ...any) *yaml.Node {
	n := &yaml.Node{Kind: yaml.MappingNode}
	for i := 0; i+1 < len(pairs); i += 2 {
		n.Content = append(n.Content, scalar("!!str", pairs[i].(string)), pairs[i+1].(*yaml.Node))
	}
	return n
}

func scalar(tag, value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value}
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

// file — файл комментариев: из списков общего контекста у него только comments.
type file struct {
	Context  *int      `yaml:"context"`
	Map      *string   `yaml:"map"`
	Comments *[]thread `yaml:"comments"`
}

type thread struct {
	ID       int    `yaml:"id"`
	Ref      string `yaml:"ref"`
	Field    string `yaml:"field"`
	State    string `yaml:"state"`
	Resolved *stamp `yaml:"resolved"`
	Posts    []post `yaml:"posts"`
}

type stamp struct {
	By string `yaml:"by"`
	At string `yaml:"at"`
}

type post struct {
	By   string `yaml:"by"`
	At   string `yaml:"at"`
	Text string `yaml:"text"`
}
