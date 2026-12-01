package layertool

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
)

// Manifest — manifest.json копии утилиты (его пишет layer-tools/sync.sh): тег шаблона, форматы слоя и файлы.
type Manifest struct {
	Template string            `json:"template"`
	Tag      string            `json:"tag"`
	Commit   string            `json:"commit"`
	Formats  map[string]Format `json:"formats"`
	Files    map[string]string `json:"files"`
}

// Format — номер формата (const схемы) и отпечатки схемы у тегов шаблона с этим номером; Schema — путь в форке.
type Format struct {
	Version int               `json:"version"`
	Schema  string            `json:"schema"`
	SHA256  map[string]string `json:"sha256"`
}

func readManifest(dir string) (Manifest, error) {
	data, err := fs.ReadFile(os.DirFS(dir), "manifest.json")
	if err != nil {
		return Manifest{}, fmt.Errorf("layertool: manifest in %s: %w", dir, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var m Manifest
	if err := dec.Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("layertool: manifest in %s: %w", dir, err)
	}
	if m.Tag == "" || len(m.Formats) == 0 {
		return Manifest{}, fmt.Errorf("layertool: manifest in %s names no tag or formats", dir)
	}
	return m, nil
}

// maxSchema — схема слоя форка: у шаблона они — десятки килобайт.
const maxSchema = 1 << 20

// VerifyFork — схемы слоя форка того же номера формата, что знает утилита образа, с отпечатком её тега или прежнего
// тега шаблона; иначе ErrFormatVersionMismatch: одного номера мало — совместимая правка схемы его не поднимает.
func (t *Tool) VerifyFork(ctx context.Context, fork string) error {
	r, err := t.openFork(fork)
	if err != nil {
		return err
	}
	return errors.Join(t.verify(ctx, r), r.Close())
}

func (t *Tool) verify(ctx context.Context, r *os.Root) error {
	for _, key := range slices.Sorted(maps.Keys(t.manifest.Formats)) {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("layertool: %w", err)
		}
		f := t.manifest.Formats[key]
		data, err := readRegular(r, f.Schema, maxSchema)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return fmt.Errorf("%w: %s: %w", ErrFormatVersionMismatch, key, err)
		case err != nil:
			return err
		}
		if v := schemaVersion(data, key); v != f.Version {
			return fmt.Errorf("%w: %s format %d in the strategy, the utility of %s knows %d", ErrFormatVersionMismatch, key, v, t.manifest.Tag, f.Version)
		}
		sum := sha256.Sum256(data)
		if !slices.Contains(slices.Collect(maps.Values(f.SHA256)), hex.EncodeToString(sum[:])) {
			return fmt.Errorf("%w: %s schema is newer than the utility of %s or edited", ErrFormatVersionMismatch, key, t.manifest.Tag)
		}
	}
	return nil
}

// schemaVersion — const свойства key в корне схемы; 0 — схемы нет или номер не число.
func schemaVersion(data []byte, key string) int {
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if json.Unmarshal(data, &schema) != nil {
		return 0
	}
	var property struct {
		Const int `json:"const"`
	}
	if json.Unmarshal(schema.Properties[key], &property) != nil {
		return 0
	}
	return property.Const
}
