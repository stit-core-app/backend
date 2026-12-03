package mapfile_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/mapfile"
)

// base — карта со всеми полями, на которых держатся ссылки: ряд с каналом, вход-объект и средство с каналом,
// совместная точка, таблицы решений точки и триггера (у строки триггера — подпись ветки), веха, линия, зона,
// коридор и легенда.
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
          label: Да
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

// Карта примера клиники разобрана, её ссылки целы, а адреса частей — те же, что у утилиты слоя (index --json;
// подготовка — не часть файла карты).
func TestParse_Clinic(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "test", "fixtures", "strategy", "docs", "xpm", "zapis-k-vrachu", "map.yaml"))
	require.NoError(t, err)

	doc, err := mapfile.New().Parse(data)

	require.NoError(t, err)
	require.NoError(t, doc.Validate())
	got := map[string]string{}
	for _, p := range doc.Parts("zapis-k-vrachu") {
		got[p.Ref] = p.Kind
	}
	require.Equal(t, referenceParts(t), got)
}

// referenceParts — адреса и виды частей карты примера клиники по index --json утилиты слоя, без подготовки.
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
	for ref, e := range index["docs/xpm/zapis-k-vrachu"]["map.yaml"].Elements {
		if e.Kind != "prep" {
			out[ref] = e.Kind
		}
	}
	require.Len(t, out, 54)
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
		{"point row with a label", "          verdict: подходит\n", "          verdict: подходит\n          label: Да\n"},
		{"unknown row key", "          label: Да\n", "          label: Да\n          color: red\n"},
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

// Объект карты шире 256 ключей — ErrInvalidMap до декодера: повторы ключей он ищет попарно, а разделы узла схема слоя
// не ограничивает. Ровно 256 разделов и длинный список проходят: предел — только у объекта.
func TestParse_WideObject(t *testing.T) {
	t.Parallel()
	name := "    name: Записаться\n"
	require.Contains(t, base, name)
	node := func(sections, actions int) []byte {
		var b strings.Builder
		b.WriteString(name + "    sections:\n")
		for i := range sections {
			b.WriteString("      раздел " + strconv.Itoa(i) + ": [пункт]\n")
		}
		b.WriteString("    actions:\n" + strings.Repeat("      - действие\n", actions))
		return []byte(strings.Replace(base, name, b.String(), 1))
	}

	_, err := mapfile.New().Parse(node(256, 1000))
	require.NoError(t, err)

	_, err = mapfile.New().Parse(node(257, 1))
	require.ErrorIs(t, err, xpm.ErrInvalidMap)
	require.ErrorContains(t, err, "more than 256 keys in an object")
}

// Дерево для JSON — тот же файл: значения по типам YAML, id в кавычках — строка, псевдоним и слияние «<<» раскрыты.
func TestTree(t *testing.T) {
	t.Parallel()
	data := strings.NewReplacer(
		"    name: Пациент\n", "    name: &who Пациент\n",
		"      - text: Номер полиса\n", "      - &policy\n        text: Номер полиса\n",
		"    means:\n", "      - text: *who\n      - <<: *policy\n        text: Полис\n    means:\n",
	).Replace(base)

	tree, err := mapfile.New().Tree([]byte(data))

	require.NoError(t, err)
	require.Equal(t, 4, tree["xpm"])
	require.Equal(t, map[string]any{"name": "Карта", "modality": "как есть", "status": "draft"}, tree["map"])
	point := tree["nodes"].([]any)[0].(map[string]any)
	require.Equal(t, "1", point["id"])
	trigger := tree["nodes"].([]any)[2].(map[string]any)
	require.Equal(t, map[string]any{"columns": []any{"Условие"}, "rows": []any{
		map[string]any{"cells": []any{"Да"}, "to": "1", "label": "Да"},
	}}, trigger["table"], "the label of a branch is in the tree")
	require.Equal(t, []any{
		"Желание попасть к врачу",
		map[string]any{"text": "Номер полиса", "nature": "данные", "channel": "web"},
		map[string]any{"text": "Пациент"},
		map[string]any{"text": "Полис", "nature": "данные", "channel": "web"},
	}, point["in"])
	_, err = json.Marshal(tree)
	require.NoError(t, err)
}

// Модальность и цель — из паспорта файла как есть, без проверок схемы: псевдоним раскрыт, лишний ключ не мешает; цели
// или паспорта нет — пусто; не YAML или паспорт не объект — ошибка.
func TestPassport(t *testing.T) {
	t.Parallel()
	clinic, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "test", "fixtures", "strategy", "docs", "xpm", "zapis-k-vrachu", "map.yaml"))
	require.NoError(t, err)
	codec := mapfile.New()
	for data, want := range map[string]xpm.Passport{
		string(clinic): {
			Modality: "как есть",
			Purpose: "Увидеть, где сеть теряет пациентов между желанием попасть к врачу и заключением на руках, и выбрать " +
				"участки для переделки записи",
		},
		"xpm: 4\nnote: &m гибрид\nmap:\n  extra: 1\n  modality: *m\n  purpose: Найти потери\n": {
			Modality: "гибрид", Purpose: "Найти потери",
		},
		"xpm: 4\nmap:\n  modality: как будет\n": {Modality: "как будет"},
		"xpm: 4\n": {},
	} {
		got, err := codec.Passport([]byte(data))
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	for _, data := range []string{"map: [\n", "map: как есть\n"} {
		_, err := codec.Passport([]byte(data))
		require.ErrorContains(t, err, "map passport", data)
	}
}

// Карту примера клиники дерево JSON принимает, а части карты на месте.
func TestTree_Clinic(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "test", "fixtures", "strategy", "docs", "xpm", "zapis-k-vrachu", "map.yaml"))
	require.NoError(t, err)

	tree, err := mapfile.New().Tree(data)

	require.NoError(t, err)
	out, err := json.Marshal(tree)
	require.NoError(t, err)
	var back map[string]any
	require.NoError(t, json.Unmarshal(out, &back))
	require.NotEmpty(t, back["lanes"])
	require.NotEmpty(t, back["nodes"])
}

// Ключ объекта — строкой, и псевдоним в ключе тоже, а его узел-значение остаётся числом; дата, бесконечность и NaN —
// текстом файла: дерево принимает JSON.
func TestTree_JSONValues(t *testing.T) {
	t.Parallel()
	data := "xpm: 4\nnodes:\n  - id: &n 7\n    sections:\n      1: [a]\n      true: [b]\n      *n : [c]\n" +
		"    at: 2026-11-30\n    seen: 2026-11-30T10:00:00+03:00\n    values: [.nan, .inf, -.Inf, 1.5, null, yes]\n"

	tree, err := mapfile.New().Tree([]byte(data))

	require.NoError(t, err)
	require.Equal(t, map[string]any{"xpm": 4, "nodes": []any{map[string]any{
		"id":       7,
		"sections": map[string]any{"1": []any{"a"}, "true": []any{"b"}, "7": []any{"c"}},
		"at":       "2026-11-30",
		"seen":     "2026-11-30T10:00:00+03:00",
		"values":   []any{".nan", ".inf", "-.Inf", 1.5, nil, "yes"},
	}}}, tree)
	_, err = json.Marshal(tree)
	require.NoError(t, err)
}

// Не YAML или не объект — ошибка: в базе такого файла нет, это сбой.
func TestTree_Invalid(t *testing.T) {
	t.Parallel()
	for _, data := range []string{"xpm: [", "- a\n- b\n"} {
		_, err := mapfile.New().Tree([]byte(data))
		require.Error(t, err, data)
	}
}
