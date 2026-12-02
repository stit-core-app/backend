package xpm

import (
	"fmt"
	"slices"
	"strings"
)

// MapDocument — карта по схеме слоя: паспорт и части со ссылками друг на друга. Остальные поля частей — в исходнике
// карты (Map.Source): их проверяют строгий разбор и утилита слоя.
type MapDocument struct {
	Name      string
	Status    string
	Lanes     []Lane
	Stages    []Stage
	Channels  []string
	Nodes     []Node
	Links     []Link
	Zones     []Zone
	Corridors []Corridor
}

type Lane struct {
	ID   string
	Rows []Row
}

type Row struct {
	ID      string
	Channel string
}

type Stage struct {
	ID   string
	From string
}

// Node — узел карты: вид (point, trigger, event), дорожка и ряд, веха, к которой пристыкован, каналы узла, его входов,
// выходов и средств и узлы, в которые ведут строки таблицы решений.
type Node struct {
	ID       string
	Type     string
	Lane     string
	Row      string
	Attach   string
	Channels []string
	Targets  []string
}

type Link struct {
	From    string
	To      string
	Channel string
}

type Zone struct {
	ID    string
	From  string
	To    string
	Lanes []string
}

type Corridor struct {
	ID    string
	From  string
	To    string
	Event string
}

// Validate — паспорт и части по схеме слоя: имя карты, статус, хотя бы одна дорожка, id частей по образцу и без
// повторов в своём списке, вид узла — ErrInvalidMap; ссылки внутри карты — на дорожку и её ряд, узел и канал, которые
// есть, иначе ErrBrokenReference с тем, кто ссылается.
func (d MapDocument) Validate() error {
	if invalid := d.invalid(); len(invalid) > 0 {
		return fmt.Errorf("%w: %s", ErrInvalidMap, strings.Join(invalid, "; "))
	}
	if broken := d.broken(); len(broken) > 0 {
		return fmt.Errorf("%w: %s", ErrBrokenReference, strings.Join(broken, "; "))
	}
	return nil
}

func (d MapDocument) invalid() []string {
	var out []string
	if strings.TrimSpace(d.Name) == "" || !slices.Contains(mapStatuses, d.Status) {
		out = append(out, "passport: no name or unknown status")
	}
	if len(d.Lanes) == 0 {
		out = append(out, "no lanes")
	}
	lists := map[string][]string{"lanes": {}, "stages": {}, "channels": d.Channels, "nodes": {}, "zones": {}, "corridors": {}}
	for _, l := range d.Lanes {
		lists["lanes"] = append(lists["lanes"], l.ID)
		rows := make([]string, 0, len(l.Rows))
		for _, r := range l.Rows {
			rows = append(rows, r.ID)
		}
		out = append(out, badIDs("rows of lane "+l.ID, rows)...)
	}
	for _, s := range d.Stages {
		lists["stages"] = append(lists["stages"], s.ID)
	}
	for _, n := range d.Nodes {
		lists["nodes"] = append(lists["nodes"], n.ID)
		if !slices.Contains(nodeTypes, n.Type) {
			out = append(out, fmt.Sprintf("node %s: unknown type %q", n.ID, n.Type))
		}
	}
	for _, z := range d.Zones {
		lists["zones"] = append(lists["zones"], z.ID)
	}
	for _, c := range d.Corridors {
		lists["corridors"] = append(lists["corridors"], c.ID)
	}
	for _, name := range []string{"lanes", "stages", "channels", "nodes", "zones", "corridors"} {
		out = append(out, badIDs(name, lists[name])...)
	}
	return out
}

// badIDs — id не по образцу и повторы в списке.
func badIDs(list string, ids []string) []string {
	var out []string
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		switch {
		case !idPattern.MatchString(id):
			out = append(out, fmt.Sprintf("%s: id %q", list, id))
		case seen[id]:
			out = append(out, fmt.Sprintf("%s: id %s repeats", list, id))
		}
		seen[id] = true
	}
	return out
}

func (d MapDocument) broken() []string {
	lanes, rows := map[string]bool{}, map[string]map[string]bool{}
	for _, l := range d.Lanes {
		lanes[l.ID], rows[l.ID] = true, map[string]bool{}
		for _, r := range l.Rows {
			rows[l.ID][r.ID] = true
		}
	}
	nodes, channels := map[string]bool{}, map[string]bool{}
	for _, n := range d.Nodes {
		nodes[n.ID] = true
	}
	for _, c := range d.Channels {
		channels[c] = true
	}
	var out []string
	missing := func(who, what string, ok bool, id string) {
		if !ok {
			out = append(out, fmt.Sprintf("%s: no %s %s", who, what, id))
		}
	}
	channel := func(who, id string) { missing(who, "channel", id == "" || channels[id], id) }
	node := func(who, id string) { missing(who, "node", id == "" || nodes[id], id) }
	for _, l := range d.Lanes {
		for _, r := range l.Rows {
			channel("lane "+l.ID+" row "+r.ID, r.Channel)
		}
	}
	for _, n := range d.Nodes {
		who := n.Type + " " + n.ID
		missing(who, "lane", lanes[n.Lane], n.Lane)
		missing(who, "row", n.Row == "" || !lanes[n.Lane] || rows[n.Lane][n.Row], n.Row)
		node(who, n.Attach)
		for _, c := range n.Channels {
			channel(who, c)
		}
		for _, t := range n.Targets {
			node(who, t)
		}
	}
	for _, s := range d.Stages {
		node("stage "+s.ID, s.From)
	}
	for _, l := range d.Links {
		who := "link " + l.From + "→" + l.To
		missing(who, "node", nodes[l.From], l.From)
		missing(who, "node", nodes[l.To], l.To)
		channel(who, l.Channel)
	}
	for _, z := range d.Zones {
		missing("zone "+z.ID, "node", nodes[z.From], z.From)
		missing("zone "+z.ID, "node", nodes[z.To], z.To)
		for _, l := range z.Lanes {
			missing("zone "+z.ID, "lane", lanes[l], l)
		}
	}
	for _, c := range d.Corridors {
		missing("corridor "+c.ID, "node", nodes[c.From], c.From)
		node("corridor "+c.ID, c.To)
		missing("corridor "+c.ID, "node", nodes[c.Event], c.Event)
	}
	return out
}

// Order — порядок списков карты по файлу.
func (d MapDocument) Order() ListOrder {
	o := ListOrder{Stages: []string{}, Channels: append([]string{}, d.Channels...), Nodes: []string{}, Zones: []string{}, Corridors: []string{}}
	for _, s := range d.Stages {
		o.Stages = append(o.Stages, s.ID)
	}
	for _, n := range d.Nodes {
		o.Nodes = append(o.Nodes, n.ID)
	}
	for _, z := range d.Zones {
		o.Zones = append(o.Zones, z.ID)
	}
	for _, c := range d.Corridors {
		o.Corridors = append(o.Corridors, c.ID)
	}
	return o
}

// Parts — адреса частей карты slug по порядку файла: карта, дорожки, этапы, каналы, узлы по виду, зоны, коридоры.
// У линий и легенды своего адреса нет: они — поля карты.
func (d MapDocument) Parts(slug string) []Part {
	parts := []Part{{Kind: "map", Ref: "xpm:map:" + slug}}
	add := func(kind, id string) {
		parts = append(parts, Part{Kind: kind, Ref: "xpm:" + kind + ":" + slug + "/" + id})
	}
	for _, l := range d.Lanes {
		add("lane", l.ID)
	}
	for _, s := range d.Stages {
		add("stage", s.ID)
	}
	for _, c := range d.Channels {
		add("channel", c)
	}
	for _, n := range d.Nodes {
		add(n.Type, n.ID)
	}
	for _, z := range d.Zones {
		add("zone", z.ID)
	}
	for _, c := range d.Corridors {
		add("corridor", c.ID)
	}
	return parts
}
