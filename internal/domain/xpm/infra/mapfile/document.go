package mapfile

import (
	"fmt"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
)

// notFor — поля, которых нет у узла этого вида (allOf схемы).
var notFor = map[string][]string{
	"point":   {"role", "source", "code", "attach"},
	"trigger": {"role", "attach", "optional", "condition", "control", "joint"},
	"event":   {"table", "optional", "condition", "control", "joint"},
}

// misplaced — поля узлов не своего вида, как их запрещает схема: у ключевой точки нет роли вехи и пристыковки, у
// триггера — условия и контроля, у события — таблицы; строка таблицы точки — без перехода и подписи ветки, триггера —
// без вердикта.
func (f *file) misplaced() []string {
	var out []string
	for _, n := range f.Nodes {
		present := map[string]bool{
			"role": n.Role != nil, "source": n.Source != nil, "code": n.Code != nil, "attach": n.Attach != nil,
			"optional": n.Optional != nil, "condition": n.Condition != nil, "control": n.Control != nil,
			"joint": n.Joint != nil, "table": n.Table != nil,
		}
		for _, key := range notFor[n.Type] {
			if present[key] {
				out = append(out, fmt.Sprintf("%s %s: no %s", n.Type, n.ID, key))
			}
		}
		for _, r := range tableRows(n) {
			if n.Type == "point" && (r.To != nil || r.Label != nil) || n.Type == "trigger" && r.Verdict != nil {
				out = append(out, fmt.Sprintf("%s %s: table row with to, label or verdict", n.Type, n.ID))
			}
		}
	}
	return out
}

func tableRows(n node) []tableRow {
	if n.Table == nil {
		return nil
	}
	return n.Table.Rows
}

func (f *file) document() xpm.MapDocument {
	d := xpm.MapDocument{
		Name: f.Map.Name, Status: f.Map.Status, Lanes: []xpm.Lane{}, Stages: []xpm.Stage{}, Channels: []string{},
		Nodes: []xpm.Node{}, Links: []xpm.Link{}, Zones: []xpm.Zone{}, Corridors: []xpm.Corridor{},
	}
	for _, l := range f.Lanes {
		rows := make([]xpm.Row, 0, len(l.Rows))
		for _, r := range l.Rows {
			rows = append(rows, xpm.Row{ID: r.ID, Channel: r.Channel})
		}
		d.Lanes = append(d.Lanes, xpm.Lane{ID: l.ID, Rows: rows})
	}
	for _, s := range f.Stages {
		d.Stages = append(d.Stages, xpm.Stage{ID: s.ID, From: s.From})
	}
	for _, c := range f.Channels {
		d.Channels = append(d.Channels, c.ID)
	}
	for _, n := range f.Nodes {
		d.Nodes = append(d.Nodes, xpm.Node{
			ID: n.ID, Type: n.Type, Lane: n.Lane, Row: n.Row, Attach: deref(n.Attach), Channels: nodeChannels(n), Targets: targets(n),
		})
	}
	for _, l := range f.Links {
		d.Links = append(d.Links, xpm.Link{From: l.From, To: l.To, Channel: l.Channel})
	}
	for _, z := range f.Zones {
		d.Zones = append(d.Zones, xpm.Zone{ID: z.ID, From: z.From, To: z.To, Lanes: append([]string{}, z.Lanes...)})
	}
	for _, c := range f.Corridors {
		d.Corridors = append(d.Corridors, xpm.Corridor{ID: c.ID, From: c.From, To: c.To, Event: c.Event})
	}
	return d
}

// nodeChannels — каналы узла, его входов и выходов-объектов и средств: на каждый ссылка в каналы карты.
func nodeChannels(n node) []string {
	out := append([]string{}, n.Channels...)
	for _, it := range append(append([]item{}, n.In...), n.Out...) {
		if it.Object != nil && it.Object.Channel != "" {
			out = append(out, it.Object.Channel)
		}
	}
	for _, m := range n.Means {
		if m.Channel != "" {
			out = append(out, m.Channel)
		}
	}
	return out
}

// targets — узлы, в которые ведут строки таблицы решений.
func targets(n node) []string {
	out := []string{}
	for _, r := range tableRows(n) {
		if r.To != nil {
			out = append(out, *r.To)
		}
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
