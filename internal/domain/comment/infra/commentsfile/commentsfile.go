// Package commentsfile — файл комментариев карты map.comments.yaml: строгий разбор по схеме общего контекста
// context.schema.json — лишний ключ на любой глубине, чужой тип и не тот вид файла не проходят. Значения веток
// проверяет домен, календарь — утилита слоя.
package commentsfile

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"go.yaml.in/yaml/v3"

	"git.stit.tech/stit-core-app/backend/internal/domain/comment"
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
