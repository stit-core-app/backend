package findingsfile_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/finding"
	"git.stit.tech/stit-core-app/backend/internal/domain/finding/infra/findingsfile"
	"git.stit.tech/stit-core-app/backend/internal/testkit/repopath"
)

const sample = `context: 1
map: xpm:map:clinic
findings:
  - ref: xpm:point:clinic/3
    field: name
    audit: xpm-audit
    lens: point-cut
    code: XPM-A12
    severity: предупреждение
    title: Точка названа действием
    risk: Клиент не узнает шаг
    suggestion: Назовите точку словами клиента
    evidence: "point 3: «Оформить запись»"
    at: "2026-12-03T01:40:00+03:00"
    state: принята
    decided:
      by: Аналитик
      at: "2026-12-03T01:55:00Z"
      why: Так назвал владелец
  - ref: xpm:point:clinic/5
    audit: xpm.py
    lens: check
    code: XPM-C02
    severity: предупреждение
    title: "XPM-C02 point 5: нет канала"
    risk: —
    suggestion: —
    evidence: "xpm.py check: XPM-C02"
    at: "2026-12-03T01:41:07Z"
    state: ложная
    decided:
      by: агент
      at: "2026-12-03T02:00:00Z"
      why: Канал — в соседней карте
  - ref: xpm:stage:clinic/zapis
    audit: xpm-audit
    lens: stages
    code: XPM-A03
    severity: подсказка
    title: Этап без цели
    risk: Этап не проверить
    suggestion: Добавьте цель этапа
    evidence: stage zapis
    at: "2026-12-03T01:40:00+03:00"
    state: править
    decided:
      by: Аналитик
      at: "2026-12-03T01:56:00Z"
`

func sampleDoc() finding.Document {
	return finding.Document{MapRef: "xpm:map:clinic", Findings: []finding.Finding{
		{
			Key: finding.Key{Code: "XPM-A12", Ref: "xpm:point:clinic/3", Field: "name"}, Audit: "xpm-audit", Lens: "point-cut",
			Severity: "предупреждение", Title: "Точка названа действием", Risk: "Клиент не узнает шаг",
			Suggestion: "Назовите точку словами клиента", Evidence: "point 3: «Оформить запись»", At: "2026-12-03T01:40:00+03:00",
			State: "принята", Decided: &finding.Decision{By: "Аналитик", At: "2026-12-03T01:55:00Z", Why: "Так назвал владелец"},
		},
		{
			Key: finding.Key{Code: "XPM-C02", Ref: "xpm:point:clinic/5"}, Audit: "xpm.py", Lens: "check", Severity: "предупреждение",
			Title: "XPM-C02 point 5: нет канала", Risk: "—", Suggestion: "—", Evidence: "xpm.py check: XPM-C02",
			At: "2026-12-03T01:41:07Z", State: "ложная",
			Decided: &finding.Decision{By: "агент", At: "2026-12-03T02:00:00Z", Why: "Канал — в соседней карте"},
		},
		{
			Key: finding.Key{Code: "XPM-A03", Ref: "xpm:stage:clinic/zapis"}, Audit: "xpm-audit", Lens: "stages",
			Severity: "подсказка", Title: "Этап без цели", Risk: "Этап не проверить", Suggestion: "Добавьте цель этапа",
			Evidence: "stage zapis", At: "2026-12-03T01:40:00+03:00", State: "править",
			Decided: &finding.Decision{By: "Аналитик", At: "2026-12-03T01:56:00Z"},
		},
	}}
}

// Файл находок разбирается по схеме общего контекста: записи по порядку, поле и причина — только если есть.
func TestCodec_Parse(t *testing.T) {
	t.Parallel()
	doc, err := findingsfile.New().Parse([]byte(sample))

	require.NoError(t, err)
	require.Equal(t, sampleDoc(), doc)
}

// Запись — в виде писателя файлов слоя, ключи в порядке канона; что записано, то и разбирается.
func TestCodec_Encode(t *testing.T) {
	t.Parallel()
	codec := findingsfile.New()
	doc := sampleDoc()

	data, err := codec.Encode(doc.MapRef, doc.Findings)

	require.NoError(t, err)
	require.Equal(t, sample, string(data))
	back, err := codec.Parse(data)
	require.NoError(t, err)
	require.Equal(t, doc, back)
}

func TestCodec_ParseInvalid(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		data string
		want error
	}{
		{"not YAML", "context: [1\n", finding.ErrInvalidFile},
		{"a list", "- 1\n", finding.ErrInvalidFile},
		{"unknown key", "context: 1\nmap: xpm:map:clinic\nfindings: []\nmarks: []\n", finding.ErrInvalidFile},
		{"unknown key of a record", "context: 1\nmap: xpm:map:clinic\nfindings:\n  - ref: x\n    note: y\n", finding.ErrInvalidFile},
		{"unknown key of a decision", "context: 1\nmap: xpm:map:clinic\nfindings:\n  - ref: x\n    decided:\n      when: y\n", finding.ErrInvalidFile},
		{"two documents", "context: 1\nmap: xpm:map:clinic\nfindings: []\n---\ncontext: 1\n", finding.ErrInvalidFile},
		{"no context", "map: xpm:map:clinic\nfindings: []\n", finding.ErrInvalidFile},
		{"no map", "context: 1\nfindings: []\n", finding.ErrInvalidFile},
		{"no findings", "context: 1\nmap: xpm:map:clinic\n", finding.ErrInvalidFile},
		{"other format", "context: 2\nmap: xpm:map:clinic\nfindings: []\n", finding.ErrFormatVersionMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := findingsfile.New().Parse([]byte(tc.data))

			require.ErrorIs(t, err, tc.want)
		})
	}
}

// Файл без записей разбирается в пустой список, а не в nil.
func TestCodec_ParseEmpty(t *testing.T) {
	t.Parallel()
	doc, err := findingsfile.New().Parse([]byte("context: 1\nmap: xpm:map:clinic\nfindings: []\n"))

	require.NoError(t, err)
	require.Equal(t, finding.Document{MapRef: "xpm:map:clinic", Findings: []finding.Finding{}}, doc)
}

// run.json помощника слияния: у каждой находки — аудит и время прогона; поле — только если есть; границ нет — refs
// нет.
func TestCodec_EncodeRun(t *testing.T) {
	t.Parallel()
	in := finding.RunInput{
		Audit: "xpm-audit", Lenses: []string{"point-cut", "channels"}, At: "2026-12-03T01:40:00+03:00",
		Findings: []finding.RunFinding{
			{
				Key: finding.Key{Code: "XPM-A12", Ref: "xpm:point:clinic/3", Field: "name"}, Lens: "point-cut", Severity: "предупреждение",
				Title: "t", Risk: "r", Suggestion: "s", Evidence: "e",
			},
			{
				Key: finding.Key{Code: "XPM-A20", Ref: "xpm:channel:clinic/k1"}, Lens: "channels", Severity: "ошибка",
				Title: "t2", Risk: "r2", Suggestion: "s2", Evidence: "e2",
			},
		},
	}
	codec := findingsfile.New()

	data, err := codec.EncodeRun(in)

	require.NoError(t, err)
	require.JSONEq(t, `{"audit":"xpm-audit","lenses":["point-cut","channels"],"findings":[
		{"ref":"xpm:point:clinic/3","field":"name","audit":"xpm-audit","lens":"point-cut","code":"XPM-A12",
		 "severity":"предупреждение","title":"t","risk":"r","suggestion":"s","evidence":"e","at":"2026-12-03T01:40:00+03:00"},
		{"ref":"xpm:channel:clinic/k1","audit":"xpm-audit","lens":"channels","code":"XPM-A20",
		 "severity":"ошибка","title":"t2","risk":"r2","suggestion":"s2","evidence":"e2","at":"2026-12-03T01:40:00+03:00"}]}`,
		string(data))

	in.Refs, in.Findings = []string{"xpm:point:clinic/3"}, nil
	data, err = codec.EncodeRun(in)
	require.NoError(t, err)
	require.JSONEq(t, `{"audit":"xpm-audit","lenses":["point-cut","channels"],"refs":["xpm:point:clinic/3"],"findings":[]}`, string(data))
}

// Файл находок встроенной карты образа — по форме кодека и правилам записей: старт приложения кладёт его находки в базу.
func TestCodec_BuiltinFindings(t *testing.T) {
	t.Parallel()
	name := filepath.Join(filepath.Dir(repopath.Migrations()), "builtin", "maps", "clinic", "zapis-k-vrachu", "map.findings.yaml")
	data, err := os.ReadFile(name)
	require.NoError(t, err)
	doc, err := findingsfile.New().Parse(data)
	require.NoError(t, err)
	require.Equal(t, "xpm:map:zapis-k-vrachu", doc.MapRef)
	require.NotEmpty(t, doc.Findings)
	tr := finding.NewTrusted(finding.TrustedDeps{Codec: findingsfile.New()})
	_, err = tr.PrepareFindings(context.Background(), "zapis-k-vrachu", data)
	require.NoError(t, err)
}
