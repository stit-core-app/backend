package mapfile

import (
	"fmt"
	"strconv"
	"strings"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
)

// New — map.yaml новой карты in в виде писателя файлов слоя, как у xpm.py new: паспорт со статусом draft без пустых
// полей, первая дорожка-актор с id actorID и пустой список узлов. Значения — строками в двойных кавычках: порядок ключей
// и вид строк ставит Format. Карта не по схеме — ошибки Parse.
func (c Codec) New(in xpm.NewMapInput, actorID string) ([]byte, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "xpm: %d\nmap:\n  name: %s\n  modality: %s\n  status: draft\n", xpm.FormatVersion,
		strconv.Quote(in.Name), strconv.Quote(in.Modality))
	for _, f := range [][2]string{{"purpose", in.Purpose}, {"context", in.Context}, {"pair", in.Pair}} {
		if f[1] != "" {
			fmt.Fprintf(&b, "  %s: %s\n", f[0], strconv.Quote(f[1]))
		}
	}
	if in.Start != "" || in.End != "" {
		b.WriteString("  boundary:\n")
		for _, f := range [][2]string{{"start", in.Start}, {"end", in.End}} {
			if f[1] != "" {
				fmt.Fprintf(&b, "    %s: %s\n", f[0], strconv.Quote(f[1]))
			}
		}
	}
	fmt.Fprintf(&b, "lanes:\n  - id: %s\n    name: %s\n    kind: актор\nnodes: []\n", strconv.Quote(actorID),
		strconv.Quote(in.Actor))
	return c.Format([]byte(b.String()))
}
