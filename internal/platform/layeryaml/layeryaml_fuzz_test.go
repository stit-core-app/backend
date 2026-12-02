package layeryaml_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"git.stit.tech/stit-core-app/backend/internal/platform/layeryaml"
)

// Свойство писателя на любом YAML, который читается: запись либо отказ ErrUnsupported, либо те же данные, и записанное
// пишется тем же текстом.
func FuzzMarshal(f *testing.F) {
	for _, seed := range []string{
		canon, "{}\n", "a: [x, {b: c}]\n# end\n", "a:\n  - &x {b: 1}\n  - *x\n", "a: |\n  x\n\n  y\n", "a: \"\\n\"\n", "- \"\\n\"\n",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		var data any
		var doc yaml.Node
		if yaml.Unmarshal([]byte(src), &data) != nil || yaml.Unmarshal([]byte(src), &doc) != nil {
			return
		}

		out, err := layeryaml.Marshal(&doc, []byte(src))
		if err != nil {
			require.ErrorIs(t, err, layeryaml.ErrUnsupported)
			return
		}
		var back any
		var again yaml.Node
		require.NoError(t, yaml.Unmarshal(out, &back), "written:\n%s", out)
		require.Equal(t, fmt.Sprintf("%#v", data), fmt.Sprintf("%#v", back), "written:\n%s", out)
		require.NoError(t, yaml.Unmarshal(out, &again))
		twice, err := layeryaml.Marshal(&again, out)
		require.NoError(t, err)
		require.Equal(t, string(out), string(twice))
	})
}
