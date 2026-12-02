package mapfile_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/mapfile"
)

// base — карта со всеми полями, на которых держатся ссылки: ряд с каналом, вход-объект и средство с каналом,
// совместная точка, таблицы решений точки и триггера, веха, линия, зона, коридор и легенда.
const base = `xpm: 4
map:
  name: Карта
  modality: как есть
  status: draft
lanes:
  - id: patient
    name: Пациент
    kind: актор
    rows:
      - id: site
        channel: web
channels:
  - id: web
    name: Сайт
nodes:
  - id: "1"
    type: point
    lane: patient
    row: site
    name: Записаться
    in:
      - Желание попасть к врачу
      - text: Номер полиса
        nature: данные
        channel: web
    means:
      - text: Форма записи
        status: есть
        channel: web
    joint:
      - Врач
      - name: Администратор
        refs:
          - ref: ajtbd:segment:x
            rel: соответствует
            claim: {state: допущение, by: агент, origin: агент}
    table:
      columns: [Условие]
      rows:
        - cells: [Да]
          verdict: подходит
  - id: С1
    type: event
    lane: patient
    name: Записан
    attach: "1"
  - id: Т1
    type: trigger
    lane: patient
    name: Звонок
    table:
      columns: [Условие]
      rows:
        - cells: [Да]
          to: "1"
links:
  - from: "1"
    to: С1
    type: ток
    channel: web
zones:
  - id: z1
    kind: серая зона
    from: "1"
    to: С1
    lanes: [patient]
corridors:
  - id: k1
    from: С1
    event: С1
legend:
  - sign: ₽
    meaning: Деньги
`

func TestParse(t *testing.T) {
	t.Parallel()
	doc, err := mapfile.New().Parse([]byte(base))

	require.NoError(t, err)
	require.Equal(t, xpm.MapDocument{
		Name: "Карта", Status: "draft",
		Lanes:    []xpm.Lane{{ID: "patient", Rows: []xpm.Row{{ID: "site", Channel: "web"}}}},
		Stages:   []xpm.Stage{},
		Channels: []string{"web"},
		Nodes: []xpm.Node{
			{ID: "1", Type: "point", Lane: "patient", Row: "site", Channels: []string{"web", "web"}, Targets: []string{}},
			{ID: "С1", Type: "event", Lane: "patient", Attach: "1", Channels: []string{}, Targets: []string{}},
			{ID: "Т1", Type: "trigger", Lane: "patient", Channels: []string{}, Targets: []string{"1"}},
		},
		Links:     []xpm.Link{{From: "1", To: "С1", Channel: "web"}},
		Zones:     []xpm.Zone{{ID: "z1", From: "1", To: "С1", Lanes: []string{"patient"}}},
		Corridors: []xpm.Corridor{{ID: "k1", From: "С1", Event: "С1"}},
	}, doc)
	require.NoError(t, doc.Validate())
}

// Пример клиники разобран, его ссылки целы, а адреса частей — те же, что у утилиты слоя (index --json; подготовка
// — не часть файла карты).
func TestParse_Clinic(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "test", "fixtures", "strategy", "docs", "xpm", "clinic", "map.yaml"))
	require.NoError(t, err)

	doc, err := mapfile.New().Parse(data)

	require.NoError(t, err)
	require.NoError(t, doc.Validate())
	got := map[string]string{}
	for _, p := range doc.Parts("clinic") {
		got[p.Ref] = p.Kind
	}
	require.Equal(t, referenceParts(t), got)
}

// referenceParts — адреса и виды частей карты клиники по index --json утилиты слоя, без подготовки.
func referenceParts(t *testing.T) map[string]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "platform", "layertool", "testdata", "clinic-index.json"))
	require.NoError(t, err)
	var index map[string]map[string]struct {
		Elements map[string]struct {
			Kind string `json:"kind"`
		} `json:"elements"`
	}
	require.NoError(t, json.Unmarshal(data, &index))
	out := map[string]string{}
	for ref, e := range index["docs/xpm/clinic"]["map.yaml"].Elements {
		if e.Kind != "prep" {
			out[ref] = e.Kind
		}
	}
	require.Len(t, out, 51)
	return out
}

// Не по схеме — ErrInvalidMap: лишний ключ на любой глубине, в том числе у объекта поля «строка или объект», чужой
// тип, не один документ, нет номера формата или паспорта, поле узла не своего вида.
func TestParse_Invalid(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		old, new string
	}{
		{"unknown top key", "legend:", "colors: []\nlegend:"},
		{"unknown lane key", "    kind: актор\n", "    kind: актор\n    color: red\n"},
		{"unknown item key", "        nature: данные\n", "        nature: данные\n        weight: 1\n"},
		{"unknown deep key in a participant", "origin: агент}", "origin: агент, note: x}"},
		{"wrong type", "    kind: актор\n", "    kind: [актор]\n"},
		{"second document", "legend:", "---\nlegend:"},
		{"no format number", "xpm: 4\n", ""},
		{"no passport", "map:\n  name: Карта\n  modality: как есть\n  status: draft\n", ""},
		{"attach of a point", "    row: site\n", "    row: site\n    attach: С1\n"},
		{"optional trigger", "    name: Звонок\n", "    name: Звонок\n    optional: true\n"},
		{"event with a table", "    attach: \"1\"\n", "    attach: \"1\"\n    table: {columns: [], rows: []}\n"},
		{"point row with to", "          verdict: подходит\n", "          verdict: подходит\n          to: С1\n"},
		{"trigger row with verdict", "          to: \"1\"\n", "          to: \"1\"\n          verdict: да\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Contains(t, base, tc.old)
			_, err := mapfile.New().Parse([]byte(strings.Replace(base, tc.old, tc.new, 1)))
			require.ErrorIs(t, err, xpm.ErrInvalidMap)
		})
	}
	_, err := mapfile.New().Parse(nil)
	require.ErrorIs(t, err, xpm.ErrInvalidMap, "an empty file")
}

// Другой номер формата — не ошибка разбора, а формат, которого приложение не знает.
func TestParse_FormatVersion(t *testing.T) {
	t.Parallel()
	_, err := mapfile.New().Parse([]byte(strings.Replace(base, "xpm: 4", "xpm: 5", 1)))

	require.ErrorIs(t, err, xpm.ErrFormatVersionMismatch)
	require.NotErrorIs(t, err, xpm.ErrInvalidMap)
}

// Якорь вне объекта поля «строка или объект» — псевдоним значения и слияние «<<» — разбор принимает, как утилита слоя.
func TestParse_AnchorsOutsideObject(t *testing.T) {
	t.Parallel()
	data := strings.NewReplacer(
		"    name: Пациент\n", "    name: &who Пациент\n",
		"      - text: Номер полиса\n", "      - &policy\n        text: Номер полиса\n",
		"    means:\n", "      - text: *who\n      - <<: *policy\n        text: Полис\n    means:\n",
	).Replace(base)
	require.NotEqual(t, base, data)

	doc, err := mapfile.New().Parse([]byte(data))

	require.NoError(t, err)
	require.Equal(t, []string{"web", "web", "web"}, doc.Nodes[0].Channels, "the merged object keeps its channel")
}

// Псевдоним на объект поля «строка или объект» не копирует текст: десятки тысяч ссылок на объект с длинным текстом
// разбираются в пределах памяти и времени. Тест не параллельный: счётчик выделенной памяти — общий на процесс.
func TestParse_AliasBloat(t *testing.T) {
	var b strings.Builder
	b.WriteString("    in:\n      - &o {text: \"" + strings.Repeat("я", 8<<10) + "\", nature: данные}\n")
	for range 20000 {
		b.WriteString("      - *o\n")
	}
	data := strings.Replace(base, "    in:\n      - Желание попасть к врачу\n", b.String(), 1)
	require.NotEqual(t, base, data)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()

	_, err := mapfile.New().Parse([]byte(data))

	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)
	require.NoError(t, err)
	require.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(64<<20), "bytes allocated by the parse")
	require.Less(t, elapsed, 10*time.Second)
}
