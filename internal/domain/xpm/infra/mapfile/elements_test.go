package mapfile_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
	"git.stit.tech/stit-core-app/backend/internal/domain/xpm/infra/mapfile"
	"git.stit.tech/stit-core-app/backend/internal/testkit/repopath"
)

func clinicGolden(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "format", "clinic.yaml"))
	require.NoError(t, err)
	return string(data)
}

func raw(s string) json.RawMessage { return json.RawMessage(s) }

// Элементы карты — по адресу, в порядке файла: карта целиком — паспорт с линиями и легендой, дальше дорожки, этапы,
// каналы, узлы по своему виду, зоны и коридоры; дорожки — сверху вниз.
func TestElements_Clinic(t *testing.T) {
	t.Parallel()

	got, err := mapfile.New().Elements([]byte(clinicGolden(t)), "clinic")

	require.NoError(t, err)
	require.Equal(t, []string{"patient", "admin", "doctor", "lab"}, got.Lanes)
	require.Equal(t, []string{"xpm:map:clinic", "xpm:lane:clinic/patient"}, got.Refs[:2])
	require.Contains(t, got.Refs, "xpm:event:clinic/С1")
	require.Contains(t, got.Refs, "xpm:trigger:clinic/Т1")
	require.Contains(t, got.Refs, "xpm:point:clinic/7.1")
	require.Equal(t, []string{"xpm:zone:clinic/z1", "xpm:zone:clinic/z2", "xpm:corridor:clinic/k1"}, got.Refs[len(got.Refs)-3:])
	require.Len(t, got.Values, len(got.Refs))
	var whole map[string]any
	require.NoError(t, json.Unmarshal(got.Values["xpm:map:clinic"], &whole))
	require.Equal(t, "Запись к врачу", whole["name"])
	require.Len(t, whole["links"], 35)
	require.Len(t, whole["legend"], 4)
	require.JSONEq(t, `{"id":"С1","type":"event","lane":"patient","name":"Появились симптомы","role":"старт"}`,
		string(got.Values["xpm:event:clinic/С1"]))
}

// deep — значение JSON глубже, чем бывает в файлах слоя: писатель его не пишет.
func deep() string { return strings.Repeat("[", 101) + strings.Repeat("]", 101) }

// Списки и значения под псевдонимами читаются как их якоря.
func TestElements_Aliases(t *testing.T) {
	t.Parallel()

	got, err := mapfile.New().Elements([]byte("xpm: 4\nmap: {name: Карта, x-lanes: &ls [{id: a}]}\nlanes: *ls\n"), "s")

	require.NoError(t, err)
	require.Equal(t, []string{"a"}, got.Lanes)
	require.Equal(t, []string{"xpm:map:s", "xpm:lane:s/a"}, got.Refs)
}

func TestElements_Invalid(t *testing.T) {
	t.Parallel()
	for _, data := range []string{
		"- a\n", "{", "xpm: 4\nmap: {name: x}\nnodes:\n  - {id: '1', type: point, n: .nan}\n",
		"xpm: 4\nlanes:\n  - {id: a}\n  - {id: a, name: Повтор}\n", "xpm: 4\nmap: {name: x, deep: " + deep() + "}\n",
	} {
		_, err := mapfile.New().Elements([]byte(data), "clinic")
		require.ErrorIs(t, err, xpm.ErrInvalidMap, data)
	}
}

// Карта, начатая файлами: журнала нет — перенос добавляет все элементы в порядке файла; карта, собранная из переноса,
// — та же по данным и порядку дорожек, и новый перенос пуст.
func TestRebuild_PullExplainsTheFiles(t *testing.T) {
	t.Parallel()
	codec := mapfile.New()
	for name, path := range examples() {
		if name == "seeded" {
			continue // карта с находками утилиты, среди них повтор id: элементами её не прочесть (TestElements_Invalid)
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src, err := os.ReadFile(path)
			require.NoError(t, err)
			files, err := codec.Elements(src, "clinic")
			require.NoError(t, err)
			empty, err := codec.Rebuild("clinic", nil)
			require.NoError(t, err)

			pull := xpm.Transfer("clinic", empty.Elements, files)

			refs := []string{}
			for _, it := range pull {
				require.Equal(t, xpm.OpAdd, it.Op, it.Ref)
				refs = append(refs, it.Ref)
			}
			require.Equal(t, files.Refs, refs)
			rebuilt, err := codec.Rebuild("clinic", pull)
			require.NoError(t, err)
			require.Zero(t, rebuilt.Skipped)
			require.True(t, rebuilt.Elements.Explains(files))
			require.Empty(t, xpm.Transfer("clinic", rebuilt.Elements, files))
		})
	}
}

// Элемент правки, который не встаёт, пропускается и считается; перестановка за соседа, которого нет, оставляет
// элемент на месте и не считается; элементы подготовки карты — не её файла.
func TestRebuild_Skipped(t *testing.T) {
	t.Parallel()
	lane := func(id string) json.RawMessage { return raw(`{"id":"` + id + `","name":"` + id + `"}`) }

	got, err := mapfile.New().Rebuild("s", []xpm.Item{
		{Ref: "xpm:lane:s/a", Op: xpm.OpAdd, After: lane("a")},
		{Ref: "xpm:lane:s/b", Op: xpm.OpAdd, After: lane("b")},
		{Ref: "xpm:lane:s/b", Op: xpm.OpMove, Before: raw(`"a"`), After: raw(`null`)},
		{Ref: "xpm:lane:s/a", Op: xpm.OpAdd, After: lane("a")},
		{Ref: "xpm:lane:s/c", Field: "name", Op: xpm.OpChange, Before: raw(`"c"`), After: raw(`"C"`)},
		{Ref: "xpm:lane:other/a", Op: xpm.OpRemove, Before: lane("a")},
		{Ref: "xpm:prep:s", Field: "status", Op: xpm.OpChange, Before: raw(`{}`), After: raw(`{}`)},
		{Ref: "xpm:lane:s/a", Op: xpm.OpMove, Before: raw(`"b"`), After: raw(`"gone"`)},
	})

	require.NoError(t, err)
	require.Equal(t, 3, got.Skipped)
	require.Equal(t, []string{"b", "a"}, got.Elements.Lanes)

	_, err = mapfile.New().Rebuild("s", []xpm.Item{{Ref: "xpm:lane:s/a", Op: xpm.OpAdd, After: raw(`{"id":"a","x":` + deep() + `}`)}})
	require.ErrorIs(t, err, xpm.ErrInvalidMap, "a value the writer does not write")
}

// Правка ложится в файл на место: поле, новый элемент, удаление, перестановка и поле карты, — остальное байт в байт как
// у писателя, с комментариями.
func TestApply(t *testing.T) {
	t.Parallel()
	golden := clinicGolden(t)
	tests := []struct {
		name  string
		items []xpm.Item
		want  func(s string) string
	}{
		{
			"a field of a point",
			[]xpm.Item{{Ref: "xpm:point:clinic/1", Field: "name", Op: xpm.OpChange, Before: raw(`"Хочу к врачу!"`), After: raw(`"Хочу к врачу"`)}},
			func(s string) string {
				return strings.Replace(s, "    name: Хочу к врачу!\n", "    name: Хочу к врачу\n", 1)
			},
		},
		{
			"a field removed and added",
			[]xpm.Item{
				{Ref: "xpm:channel:clinic/sms", Field: "note", Op: xpm.OpAdd, After: raw(`"Напоминание за день"`)},
				{Ref: "xpm:channel:clinic/site", Field: "note", Op: xpm.OpRemove, Before: raw(`"Форма записи на сайте сети, расписание — из МИС"`)},
			},
			func(s string) string {
				s = strings.Replace(s, "    name: СМС\n", "    name: СМС\n    note: Напоминание за день\n", 1)
				return strings.Replace(s, "    note: Форма записи на сайте сети, расписание — из МИС\n", "", 1)
			},
		},
		{
			"a new point at the end of the nodes",
			[]xpm.Item{{Ref: "xpm:point:clinic/18", Op: xpm.OpAdd, After: raw(`{"id":"18","type":"point","lane":"patient","name":"Новая точка","in":["запрос"]}`)}},
			func(s string) string {
				return strings.Replace(s, "    role: зарубка\n\nlinks:", "    role: зарубка\n  - id: \"18\"\n    type: point\n    lane: patient\n"+
					"    name: Новая точка\n    in: [запрос]\n\nlinks:", 1)
			},
		},
		{
			"a note added to a point goes by the schema",
			[]xpm.Item{{Ref: "xpm:point:clinic/1", Field: "note", Op: xpm.OpAdd, After: raw(`"Новая заметка"`)}},
			func(s string) string {
				return strings.Replace(s, "    name: Хочу к врачу!\n    basis: решение\n",
					"    name: Хочу к врачу!\n    note: Новая заметка\n    basis: решение\n", 1)
			},
		},
		{
			"a note with a next-line character keeps it",
			[]xpm.Item{{Ref: "xpm:point:clinic/1", Field: "note", Op: xpm.OpAdd, After: raw("\"a \u0085 b\"")}},
			func(s string) string {
				return strings.Replace(s, "    name: Хочу к врачу!\n    basis: решение\n",
					"    name: Хочу к врачу!\n    note: \"a \\u0085 b\"\n    basis: решение\n", 1)
			},
		},
		{
			"a note of one line break",
			[]xpm.Item{{Ref: "xpm:point:clinic/1", Field: "note", Op: xpm.OpAdd, After: raw(`"\n"`)}},
			func(s string) string {
				return strings.Replace(s, "    name: Хочу к врачу!\n    basis: решение\n",
					"    name: Хочу к врачу!\n    note: \"\\n\"\n    basis: решение\n", 1)
			},
		},
		{
			"a whole event changed keeps its comment",
			[]xpm.Item{{
				Ref: "xpm:event:clinic/С1", Op: xpm.OpChange, Before: raw(`{}`),
				After: raw(`{"id":"С1","type":"event","lane":"patient","name":"Симптомы","role":"старт"}`),
			}},
			func(s string) string {
				return strings.Replace(s, "    name: Появились симптомы\n", "    name: Симптомы\n", 1)
			},
		},
		{
			"a lane moved after its neighbour",
			[]xpm.Item{{Ref: "xpm:lane:clinic/patient", Op: xpm.OpMove, Before: raw(`null`), After: raw(`"admin"`)}},
			func(s string) string {
				patient := s[strings.Index(s, "  - id: patient\n"):strings.Index(s, "  - id: admin\n")]
				admin := s[strings.Index(s, "  - id: admin\n"):strings.Index(s, "  - id: doctor\n")]
				return strings.Replace(s, patient+admin, admin+patient, 1)
			},
		},
		{
			"a sign added to the legend, the old signs keep their form",
			[]xpm.Item{{Ref: "xpm:map:clinic", Field: "legend", Op: xpm.OpChange, Before: raw(`[]`), After: raw(`[
				{"sign":"₽","meaning":"платная услуга вне полиса ОМС"},
				{"sign":"ОМС","meaning":"полис обязательного медицинского страхования"},
				{"sign":"МИС","meaning":"медицинская информационная система сети — расписание, карты пациентов, протоколы"},
				{"sign":"ЛИС","meaning":"лабораторная информационная система партнёра"},
				{"sign":"СМС","meaning":"сообщение на телефон"}]`)}},
			func(s string) string {
				return s + "  - {sign: СМС, meaning: сообщение на телефон}\n"
			},
		},
		{
			"a stage removed",
			[]xpm.Item{{Ref: "xpm:stage:clinic/waiting", Op: xpm.OpRemove, Before: raw(`{"id":"waiting","name":"До визита","from":"7"}`)}},
			func(s string) string {
				return strings.Replace(s, "  - id: waiting\n    name: До визита\n    from: \"7\"\n", "", 1)
			},
		},
		{
			"a lane moved up",
			[]xpm.Item{{Ref: "xpm:lane:clinic/lab", Op: xpm.OpMove, Before: raw(`"doctor"`), After: raw(`null`)}},
			func(s string) string {
				lab := s[strings.Index(s, "  - id: lab\n"):strings.Index(s, "\nstages:")]
				s = strings.Replace(s, lab, "", 1)
				return strings.Replace(s, "lanes:\n", "lanes:\n"+lab, 1)
			},
		},
		{
			"a field of the map and its links",
			[]xpm.Item{
				{Ref: "xpm:map:clinic", Field: "status", Op: xpm.OpChange, Before: raw(`"draft"`), After: raw(`"stable"`)},
				{Ref: "xpm:map:clinic", Field: "legend", Op: xpm.OpChange, Before: raw(`[]`), After: raw(`[{"sign":"₽","meaning":"платно"}]`)},
			},
			func(s string) string {
				s = strings.Replace(s, "  status: draft\n", "  status: stable\n", 1)
				head, _, _ := strings.Cut(s, "legend:\n")
				return head + "legend:\n  - {sign: ₽, meaning: платно}\n"
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := mapfile.New().Apply([]byte(golden), "clinic", tc.items)

			require.NoError(t, err)
			require.Equal(t, tc.want(golden), string(got))
			again, err := mapfile.New().Format(got)
			require.NoError(t, err)
			require.Equal(t, string(got), string(again), "the edited map is written the same")
		})
	}
}

// Элемент правки, который не встаёт в файл, — ErrInvalidMap: файл не меняется.
func TestApply_Refused(t *testing.T) {
	t.Parallel()
	golden := []byte(clinicGolden(t))
	point := raw(`{"id":"1","type":"point","lane":"patient","name":"x"}`)
	for _, it := range []xpm.Item{
		{Ref: "xpm:point:clinic/99", Field: "name", Op: xpm.OpChange, Before: raw(`"a"`), After: raw(`"b"`)},
		{Ref: "xpm:point:clinic/1", Op: xpm.OpAdd, After: point},
		{Ref: "xpm:point:clinic/19", Op: xpm.OpAdd, After: point},
		{Ref: "xpm:trigger:clinic/1", Op: xpm.OpAdd, After: point},
		{Ref: "xpm:trigger:clinic/1", Field: "name", Op: xpm.OpChange, Before: raw(`"a"`), After: raw(`"b"`)},
		{Ref: "xpm:point:clinic/99", Op: xpm.OpRemove, Before: point},
		{Ref: "xpm:point:clinic/1", Op: xpm.OpChange, Before: point, After: raw(`"text"`)},
		{Ref: "xpm:point:clinic/1", Op: "замена", After: point},
		{Ref: "xpm:point:clinic/1", Field: "id", Op: xpm.OpChange, Before: raw(`"1"`), After: raw(`"2"`)},
		{Ref: "xpm:point:clinic/1", Field: "type", Op: xpm.OpChange, Before: raw(`"point"`), After: raw(`"event"`)},
		{Ref: "xpm:point:clinic/1", Field: "note", Op: xpm.OpRemove, Before: raw(`"нет"`)},
		{Ref: "xpm:point:clinic/1", Field: "name", Op: xpm.OpMove, Before: raw(`null`), After: raw(`null`)},
		{Ref: "xpm:point:clinic/1", Field: "name", Op: xpm.OpChange, Before: raw(`"a"`), After: raw(`{`)},
		{Ref: "xpm:lane:clinic/lab", Op: xpm.OpMove, Before: raw(`"doctor"`), After: raw(`{}`)},
		{Ref: "xpm:prep:clinic", Field: "status", Op: xpm.OpChange, Before: raw(`{}`), After: raw(`{}`)},
		{Ref: "xpm:point:other/1", Field: "name", Op: xpm.OpChange, Before: raw(`"a"`), After: raw(`"b"`)},
		{Ref: "xpm:map:other", Field: "name", Op: xpm.OpChange, Before: raw(`"a"`), After: raw(`"b"`)},
		{Ref: "hm:goal:clinic/Ц-1", Op: xpm.OpRemove, Before: raw(`{}`)},
		{Ref: "xpm:map:clinic", Op: xpm.OpChange, Before: raw(`{}`), After: raw(`["not an object"]`)},
		{Ref: "xpm:map:clinic", Op: xpm.OpMove, Before: raw(`null`), After: raw(`null`)},
		{Ref: "xpm:map:clinic", Field: "pair", Op: xpm.OpRemove, Before: raw(`"x"`)},
		{Ref: "xpm:barrier:clinic/1", Op: xpm.OpRemove, Before: raw(`{}`)},
		{Ref: "xpm:point:clinic/19", Op: xpm.OpAdd, After: raw(`{`)},
		{Ref: "xpm:point:clinic/19", Op: xpm.OpAdd, After: raw(`{"type":"point","lane":"patient"}`)},
		{Ref: "xpm:map:clinic", Op: xpm.OpChange, Before: raw(`{}`), After: raw(`{`)},
		{Ref: "xpm:point:clinic/1", Field: "note", Op: xpm.OpAdd, After: raw(deep())},
	} {
		_, err := mapfile.New().Apply(golden, "clinic", []xpm.Item{it})
		require.ErrorIs(t, err, xpm.ErrInvalidMap, "%s %s %s", it.Op, it.Ref, it.Field)
	}
	_, err := mapfile.New().Apply([]byte("- a\n"), "clinic", nil)
	require.ErrorIs(t, err, xpm.ErrInvalidMap)
	_, err = mapfile.New().Apply([]byte("xpm: 4\n"), "clinic", []xpm.Item{{Ref: "xpm:map:clinic", Field: "name", Op: xpm.OpAdd, After: raw(`"x"`)}})
	require.ErrorIs(t, err, xpm.ErrInvalidMap, "no passport for a field of the map")
}

// Карта целиком: добавление ставит паспорт, линии и легенду, изменение заменяет их, удаление убирает.
func TestApply_WholeMap(t *testing.T) {
	t.Parallel()
	codec := mapfile.New()

	added, err := codec.Apply([]byte("xpm: 4\n"), "s", []xpm.Item{{
		Ref: "xpm:map:s", Op: xpm.OpAdd,
		After: raw(`{"name":"Карта","status":"draft","links":[{"from":"1","to":"2","type":"ток"}]}`),
	}})
	require.NoError(t, err)
	require.Equal(t, "xpm: 4\nmap:\n  name: Карта\n  status: draft\nlinks:\n  - {from: \"1\", to: \"2\", type: ток}\n", string(added))

	changed, err := codec.Apply(added, "s", []xpm.Item{{
		Ref: "xpm:map:s", Op: xpm.OpChange,
		After: raw(`{"name":"Карта","status":"stable","legend":[{"sign":"₽","meaning":"платно"}]}`),
	}})
	require.NoError(t, err)
	require.Equal(t, "xpm: 4\nmap:\n  name: Карта\n  status: stable\nlegend:\n  - {sign: ₽, meaning: платно}\n", string(changed))

	removed, err := codec.Apply(changed, "s", []xpm.Item{{Ref: "xpm:map:s", Op: xpm.OpRemove}})
	require.NoError(t, err)
	require.Equal(t, "xpm: 4\n", string(removed))
}

// Логическое YAML 1.1 без кавычек, которое написали руками (external: yes), правка другого элемента пишет логическим:
// в кавычках утилита слоя прочла бы строку, и карта после любой правки стала бы не по схеме.
func TestApply_YAML11Booleans(t *testing.T) {
	t.Parallel()
	src := "xpm: 4\nlanes:\n  - id: a\n    name: A\n    external: yes\nnodes:\n  - {id: \"1\", type: point, lane: a, name: Точка, wip: On}\n"

	got, err := mapfile.New().Apply([]byte(src), "s", []xpm.Item{
		{Ref: "xpm:lane:s/a", Field: "name", Op: xpm.OpChange, Before: raw(`"A"`), After: raw(`"Б"`)},
	})

	require.NoError(t, err)
	require.Equal(t, "xpm: 4\nlanes:\n  - id: a\n    name: Б\n    external: true\nnodes:\n"+
		"  - {id: \"1\", type: point, lane: a, name: Точка, wip: true}\n", string(got))
}

// Значение правки не того типа, что в схеме, — отказ, а не тихое приведение: число и логическое в поле-строке, строка
// «yes» в логическом поле, число в новом элементе; те же значения в своих типах проходят.
func TestApply_ValueTypes(t *testing.T) {
	t.Parallel()
	src := "xpm: 4\nlanes:\n  - id: a\n    name: A\n"
	for name, item := range map[string]xpm.Item{
		"number in a string field":  {Ref: "xpm:lane:s/a", Field: "name", Op: xpm.OpChange, Before: raw(`"A"`), After: raw(`5`)},
		"boolean in a string field": {Ref: "xpm:lane:s/a", Field: "name", Op: xpm.OpChange, Before: raw(`"A"`), After: raw(`true`)},
		"yes in a boolean field":    {Ref: "xpm:lane:s/a", Field: "external", Op: xpm.OpAdd, After: raw(`"yes"`)},
		"number in a new element":   {Ref: "xpm:lane:s/b", Op: xpm.OpAdd, After: raw(`{"id":"b","name":7}`)},
	} {
		_, err := mapfile.New().Apply([]byte(src), "s", []xpm.Item{item})
		require.ErrorIs(t, err, xpm.ErrInvalidMap, name)
	}

	got, err := mapfile.New().Apply([]byte(src), "s", []xpm.Item{
		{Ref: "xpm:lane:s/a", Field: "name", Op: xpm.OpChange, Before: raw(`"A"`), After: raw(`"5"`)},
		{Ref: "xpm:lane:s/a", Field: "external", Op: xpm.OpAdd, After: raw(`true`)},
	})

	require.NoError(t, err)
	require.Equal(t, "xpm: 4\nlanes:\n  - id: a\n    name: \"5\"\n    external: true\n", string(got))
}

// Значения элементов — в типах схемы, как их пишет правка: логическое YAML 1.1 в логическом поле — логическим, число в
// поле-строке — строкой. Так карта из файла, карта после правки и карта, собранная из журнала, сравниваются по смыслу,
// и журнал объясняет карту, написанную руками.
func TestElements_SchemaTypes(t *testing.T) {
	t.Parallel()
	codec := mapfile.New()
	want := raw(`{"id":"a","name":"1.5e5","external":true}`)

	got, err := codec.Elements([]byte("xpm: 4\nlanes:\n  - external: yes\n    id: a\n    name: 1.5e5\n"), "s")
	require.NoError(t, err)
	require.JSONEq(t, string(want), string(got.Values["xpm:lane:s/a"]))
	require.Equal(t, string(want), string(got.Values["xpm:lane:s/a"]), "keys in the order of the schema")

	rebuilt, err := codec.Rebuild("s", []xpm.Item{{Ref: "xpm:lane:s/a", Op: xpm.OpAdd, After: raw(`{"external":"yes","id":"a","name":1.5e5}`)}})
	require.NoError(t, err)
	require.Equal(t, string(want), string(rebuilt.Elements.Values["xpm:lane:s/a"]))
}

// Адреса элементов карты — те же и в том же порядке, что у index утилиты слоя на той же карте учебного форка (эталон
// пишет layer-tools/sync.sh); элемент подготовки — не из файла карты.
func TestElements_UtilityIndex(t *testing.T) {
	t.Parallel()
	root := filepath.Dir(repopath.Migrations())
	source, err := os.ReadFile(filepath.Join(root, "test", "fixtures", "strategy", "docs", "xpm", "zapis-k-vrachu", "map.yaml"))
	require.NoError(t, err)
	index, err := os.ReadFile(filepath.Join(root, "internal", "platform", "layertool", "testdata", "clinic-index.json"))
	require.NoError(t, err)

	got, err := mapfile.New().Elements(source, "zapis-k-vrachu")

	require.NoError(t, err)
	require.Equal(t, indexRefs(t, index), got.Refs)
}

// indexRefs — адреса элементов map.yaml карты примера клиники в выводе index утилиты, в порядке вывода, без
// подготовки.
func indexRefs(t *testing.T, data []byte) []string {
	t.Helper()
	var index map[string]map[string]struct {
		Elements json.RawMessage `json:"elements"`
	}
	require.NoError(t, json.Unmarshal(data, &index))
	dec := json.NewDecoder(bytes.NewReader(index["docs/xpm/zapis-k-vrachu"]["map.yaml"].Elements))
	_, err := dec.Token()
	require.NoError(t, err)
	refs := []string{}
	for dec.More() {
		key, err := dec.Token()
		require.NoError(t, err)
		var el struct {
			Kind string `json:"kind"`
		}
		require.NoError(t, dec.Decode(&el))
		if ref, ok := key.(string); ok && el.Kind != "prep" {
			refs = append(refs, ref)
		}
	}
	return refs
}

// Поля вида — ключи его типа в файле: у точки, триггера и события общие, у карты — паспорт с линиями и легендой; у вида
// без своего списка в файле полей нет.
func TestFields(t *testing.T) {
	t.Parallel()
	c := mapfile.New()

	require.Equal(t, []string{"id", "name", "from"}, c.Fields("stage"))
	require.Equal(t, c.Fields("point"), c.Fields("event"))
	require.Contains(t, c.Fields("trigger"), "thoughts")
	require.Equal(t, []string{
		"name", "system", "purpose", "position", "modality", "pair", "perspective", "boundary", "status", "authors", "context",
		"refs", "links", "legend",
	}, c.Fields("map"))
	require.Nil(t, c.Fields("prep"))
}
