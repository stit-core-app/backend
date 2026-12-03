package layertool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

// Key — ключ находки в файле находок: правило, адрес элемента и поле; поля нет — пусто.
type Key struct {
	Code  string `json:"code"`
	Ref   string `json:"ref"`
	Field string `json:"field"`
}

// Merged — итог слияния прогона аудита с файлом находок карты по спискам помощника общей проверки. File — новый файл
// находок, nil — записей не осталось, файла нет. Added, Updated и Removed — добавленные, обновлённые и убранные записи;
// Report — находки прогона без элемента карты, только в отчёт; Taken — находки прогона, чей ключ занят записью другого
// аудита, луча вне прогона или решением утилиты; Neighbor — находки у элемента соседней карты; Lost — решения «принята»
// и «ложная», убранные вместе с их элементом.
type Merged struct {
	File     []byte
	Added    []Key
	Updated  []Key
	Removed  []Key
	Report   []Key
	Taken    []Key
	Neighbor []Key
	Lost     []Key
}

// mergeScript — слияние помощником общей проверки, как у «context.py merge»: те же разбор прогона и индекса и
// merge_file без записи, только итог — JSON со списками, а не отчёт строками. Аргументы — скрипт помощника, файл
// находок, прогон, индекс, корень снимка и адрес карты. Слияние не идёт — код 2 и слова помощника в stderr.
const mergeScript = `import importlib.util, json, sys
script, path, run_path, index_path, repo, address = sys.argv[1:7]
spec = importlib.util.spec_from_file_location("context", script)
ctx = importlib.util.module_from_spec(spec)
sys.modules["context"] = ctx
spec.loader.exec_module(ctx)
try:
    run = ctx.load_run_file(run_path)
    res = ctx.merge_file(path, run.get("findings"), run, ctx.load_index_file(index_path), address, False, repo)
except ctx.MergeError as e:
    sys.stderr.write("\n".join(["слияние не идёт:", *e.problems]) + "\n")
    sys.exit(2)
except ctx.UsageError as e:
    sys.stderr.write(f"слияние не идёт:\n{e}\n")
    sys.exit(2)
keys = lambda items: [dict(zip(("code", "ref", "field"), ctx.record_key(x))) for x in items]
tuples = lambda items: [dict(zip(("code", "ref", "field"), k)) for k in items]
json.dump({"file": ctx.dump(res.doc) if res.doc else None, "added": tuples(res.added), "updated": tuples(res.updated),
           "removed": tuples(res.removed), "report": keys(res.report), "taken": keys(res.taken),
           "neighbor": keys(res.neighbor), "lost": keys(res.lost)}, sys.stdout, ensure_ascii=False)
`

// refused — начало слов помощника, когда слияние не идёт.
const refused = "слияние не идёт:"

// Merge — прогон аудита run (прогон run.json помощника) слит с находками карты slug форка помощником общей проверки,
// после сверки схем форка (VerifyFork). Слияние идёт на снимке, где файл карты — source из базы, а файл находок —
// findings из базы (nil — его нет), по индексу карты из xpm.py index --json того же снимка; файлы форка оно не трогает.
// Помощник не сливает прогон — ErrMergeRefused с его словами.
func (t *Tool) Merge(ctx context.Context, fork, slug string, source, findings, run []byte) (*Merged, error) {
	if !validSlug(slug) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidSlug, slug)
	}
	r, err := t.openFork(fork)
	if err != nil {
		return nil, err
	}
	merged, err := t.merge(ctx, r, slug, source, findings, run)
	if err = errors.Join(err, r.Close()); err != nil {
		return nil, err
	}
	return merged, nil
}

func (t *Tool) merge(ctx context.Context, r *os.Root, slug string, source, findings, run []byte) (*Merged, error) {
	if err := t.verify(ctx, r); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(t.cfg.TempDir, "layertool-")
	if err != nil {
		return nil, fmt.Errorf("layertool: snapshot: %w", err)
	}
	merged, err := t.runMerge(ctx, r, dir, slug, source, findings, run)
	if err = errors.Join(err, os.RemoveAll(dir)); err != nil {
		return nil, err
	}
	return merged, nil
}

func (t *Tool) runMerge(ctx context.Context, r *os.Root, dir, slug string, source, findings, run []byte) (*Merged, error) {
	s := &snapshot{fork: r, dir: dir, maxFile: t.cfg.MaxFile, room: t.cfg.MaxSnapshot, read: map[string][]byte{}}
	layer := path.Join("docs/xpm", slug)
	folder := filepath.Join(dir, filepath.FromSlash(layer))
	runFile, indexFile := filepath.Join(dir, "run.json"), filepath.Join(dir, "index.json")
	err := s.take(slug)
	if err == nil {
		err = s.replace([]File{
			{Name: layer + "/map.yaml", Data: source},
			{Name: layer + "/map.findings.yaml", Data: findings, Absent: findings == nil},
		})
	}
	var index, out []byte
	if err == nil {
		index, err = t.utility(ctx, dir, "index", filepath.Join(t.cfg.ToolsDir, "xpm-deep-dive", "scripts", "xpm.py"), "index",
			"--json", "--repo", dir, filepath.Join(folder, "map.yaml"))
	}
	if err == nil {
		err = errors.Join(os.WriteFile(runFile, run, 0o600), os.WriteFile(indexFile, index, 0o600))
	}
	if err == nil {
		out, err = t.utility(ctx, dir, "merge", "-c", mergeScript,
			filepath.Join(t.cfg.ToolsDir, "method-context", "scripts", "context.py"), filepath.Join(folder, "map.findings.yaml"),
			runFile, indexFile, dir, "xpm:map:"+slug)
	}
	if err != nil {
		return nil, err
	}
	return parseMerged(out)
}

// utility — шаг step слияния: Python образа с аргументами args на снимке dir, вывод при коде 0. Код 2 со словами
// помощника об отказе слияния — ErrMergeRefused с ними; другой код, сигнал, таймаут или вывод сверх предела —
// ErrLayerUtilityFailed.
func (t *Tool) utility(ctx context.Context, dir, step string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, t.cfg.Timeout)
	defer cancel()
	stdout, stderr := &capped{limit: t.cfg.MaxStdout}, &capped{limit: t.cfg.MaxStderr}
	cmd := exec.CommandContext(ctx, t.cfg.Python, append([]string{"-I", "-B"}, args...)...) //nolint:gosec // G204: Python, скрипты и код слияния — из образа и этого пакета, снимок — своя временная папка, slug — по образцу; shell нет
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = dir, utilityEnv, stdout, stderr, waitDelay
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case stdout.over || stderr.over:
		return nil, fmt.Errorf("%w: %s: output over the limit", ErrLayerUtilityFailed, step)
	case ctx.Err() != nil:
		return nil, fmt.Errorf("%w: %s: %w", ErrLayerUtilityFailed, step, ctx.Err())
	case err == nil:
		return stdout.buf.Bytes(), nil
	case errors.As(err, &exit) && exit.ExitCode() == 2 && strings.HasPrefix(stderr.buf.String(), refused):
		return nil, fmt.Errorf("%w: %s", ErrMergeRefused, strings.TrimSpace(strings.TrimPrefix(stderr.buf.String(), refused)))
	}
	return nil, fmt.Errorf("%w: %s: %w: %s", ErrLayerUtilityFailed, step, err, reason(stderr.buf.String()))
}

// merged — итог слияния в выводе mergeScript.
type merged struct {
	File     *string `json:"file"`
	Added    []Key   `json:"added"`
	Updated  []Key   `json:"updated"`
	Removed  []Key   `json:"removed"`
	Report   []Key   `json:"report"`
	Taken    []Key   `json:"taken"`
	Neighbor []Key   `json:"neighbor"`
	Lost     []Key   `json:"lost"`
}

// parseMerged — строго: один объект итога без лишних полей, у каждого списка — ключи с правилом и адресом.
func parseMerged(out []byte) (*Merged, error) {
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.DisallowUnknownFields()
	var m merged
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("%w: merge output: %w", ErrLayerUtilityFailed, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: merge output is not one result", ErrLayerUtilityFailed)
	}
	res := &Merged{
		Added: m.Added, Updated: m.Updated, Removed: m.Removed, Report: m.Report, Taken: m.Taken, Neighbor: m.Neighbor,
		Lost: m.Lost,
	}
	for _, list := range [][]Key{m.Added, m.Updated, m.Removed, m.Report, m.Taken, m.Neighbor, m.Lost} {
		if list == nil {
			return nil, fmt.Errorf("%w: merge output without a list", ErrLayerUtilityFailed)
		}
		for _, k := range list {
			if k.Code == "" || k.Ref == "" {
				return nil, fmt.Errorf("%w: merge output: a key without a code or a ref", ErrLayerUtilityFailed)
			}
		}
	}
	if m.File != nil {
		res.File = []byte(*m.File)
	}
	return res, nil
}
