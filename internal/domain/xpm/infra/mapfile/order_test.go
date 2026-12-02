package mapfile

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

// Порядок ключей писателя — порядок схемы слоя: поля типов разбора идут, как свойства в map.schema.json. Свойство
// схемы без поля или поле без свойства — тоже отказ: разбор и запись отстали от схемы.
func TestSchemaOrder(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "layer-tools", "xpm-deep-dive", "schemas", "map.schema.json"))
	require.NoError(t, err)
	var schema yaml.Node
	require.NoError(t, yaml.Unmarshal(data, &schema))
	types := map[string]reflect.Type{
		"": reflect.TypeFor[file](), "properties.legend.items": reflect.TypeFor[sign](),
		"$defs.claim": reflect.TypeFor[claim](), "$defs.ref": reflect.TypeFor[ref](),
		"$defs.passport": reflect.TypeFor[passport](), "$defs.passport.properties.boundary": reflect.TypeFor[boundary](),
		"$defs.lane": reflect.TypeFor[lane](), "$defs.lane.properties.rows.items": reflect.TypeFor[row](),
		"$defs.stage": reflect.TypeFor[stage](), "$defs.channel": reflect.TypeFor[channel](),
		"$defs.item.oneOf.1": reflect.TypeFor[itemObject](), "$defs.means": reflect.TypeFor[means](),
		"$defs.remedy.oneOf.1": reflect.TypeFor[remedyObject](), "$defs.barrier": reflect.TypeFor[barrier](),
		"$defs.participant.oneOf.1": reflect.TypeFor[participantObject](), "$defs.node": reflect.TypeFor[node](),
		"$defs.node.properties.table":                       reflect.TypeFor[table](),
		"$defs.node.properties.table.properties.rows.items": reflect.TypeFor[tableRow](),
		"$defs.link": reflect.TypeFor[link](), "$defs.link.properties.delay": reflect.TypeFor[delay](),
		"$defs.zone": reflect.TypeFor[zone](), "$defs.corridor": reflect.TypeFor[corridor](),
	}
	for path, typ := range types {
		props := at(t, schema.Content[0], path+".properties")
		keys := []string{}
		for i := 0; i < len(props.Content); i += 2 {
			keys = append(keys, props.Content[i].Value)
		}
		fields := []string{}
		for i := range typ.NumField() {
			fields = append(fields, strings.Split(typ.Field(i).Tag.Get("yaml"), ",")[0])
		}
		require.Equal(t, keys, fields, "properties of %q", path)
	}
}

func at(t *testing.T, n *yaml.Node, path string) *yaml.Node {
	t.Helper()
	for _, step := range strings.Split(strings.TrimPrefix(path, "."), ".") {
		found := false
		for i := 0; i+1 < len(n.Content) && !found; i += 2 {
			if n.Kind == yaml.MappingNode && n.Content[i].Value == step {
				n, found = n.Content[i+1], true
			}
		}
		if n.Kind == yaml.SequenceNode && !found {
			idx := int(step[0] - '0')
			require.Less(t, idx, len(n.Content), "step %q of %q", step, path)
			n, found = n.Content[idx], true
		}
		require.True(t, found, "step %q of %q", step, path)
	}
	return n
}
