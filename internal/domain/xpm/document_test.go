package xpm_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"git.stit.tech/stit-core-app/backend/internal/domain/xpm"
)

// sample — карта со всеми видами ссылок: ряд с каналом, узлы трёх видов, веха, таблица решений, этап, линия, зона и
// коридор.
func sample() xpm.MapDocument {
	return xpm.MapDocument{
		Name: "Запись к врачу", Status: "draft",
		Lanes: []xpm.Lane{
			{ID: "patient", Rows: []xpm.Row{{ID: "site", Channel: "web"}, {ID: "phone"}}},
			{ID: "admin"},
		},
		Stages:   []xpm.Stage{{ID: "appeal", From: "1"}},
		Channels: []string{"web", "sms"},
		Nodes: []xpm.Node{
			{ID: "С1", Type: "event", Lane: "patient"},
			{ID: "1", Type: "point", Lane: "patient", Row: "site", Channels: []string{"web", "sms"}},
			{ID: "Т1", Type: "trigger", Lane: "admin", Targets: []string{"1", "7.1"}},
			{ID: "7.1", Type: "point", Lane: "admin"},
			{ID: "С2", Type: "event", Lane: "admin", Attach: "7.1"},
		},
		Links:     []xpm.Link{{From: "1", To: "Т1", Channel: "sms"}},
		Zones:     []xpm.Zone{{ID: "z1", From: "1", To: "7.1", Lanes: []string{"admin"}}},
		Corridors: []xpm.Corridor{{ID: "k1", From: "С1", To: "С2", Event: "С2"}},
	}
}

func TestMapDocument_Validate(t *testing.T) {
	t.Parallel()
	require.NoError(t, sample().Validate())
	noTo := sample()
	noTo.Corridors[0].To = ""
	require.NoError(t, noTo.Validate(), "a corridor may run to the end of the map")
}

// Паспорт, дорожки, id и вид узла — ErrInvalidMap: каждое нарушение само по себе.
func TestMapDocument_Validate_Invalid(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		spoil func(d *xpm.MapDocument)
	}{
		{"no name", func(d *xpm.MapDocument) { d.Name = " " }},
		{"unknown status", func(d *xpm.MapDocument) { d.Status = "done" }},
		{"no lanes", func(d *xpm.MapDocument) { d.Lanes = nil; d.Nodes = nil; d.Zones = nil }},
		{"lane id repeats", func(d *xpm.MapDocument) { d.Lanes[1].ID = "patient" }},
		{"bad lane id", func(d *xpm.MapDocument) { d.Lanes[1].ID = "-admin" }},
		{"row id repeats", func(d *xpm.MapDocument) { d.Lanes[0].Rows[1].ID = "site" }},
		{"bad row id", func(d *xpm.MapDocument) { d.Lanes[0].Rows[1].ID = "" }},
		{"stage id repeats", func(d *xpm.MapDocument) { d.Stages = append(d.Stages, d.Stages[0]) }},
		{"channel id repeats", func(d *xpm.MapDocument) { d.Channels[1] = "web" }},
		{"node id repeats", func(d *xpm.MapDocument) { d.Nodes[3].ID = "1" }},
		{"bad node id", func(d *xpm.MapDocument) { d.Nodes[0].ID = "С 1" }},
		{"unknown node type", func(d *xpm.MapDocument) { d.Nodes[1].Type = "step" }},
		{"zone id repeats", func(d *xpm.MapDocument) { d.Zones = append(d.Zones, d.Zones[0]) }},
		{"corridor id repeats", func(d *xpm.MapDocument) { d.Corridors = append(d.Corridors, d.Corridors[0]) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := sample()
			tc.spoil(&d)
			require.ErrorIs(t, d.Validate(), xpm.ErrInvalidMap)
		})
	}
}

// Ссылка на дорожку, ряд, узел или канал, которых нет, — ErrBrokenReference с тем, кто ссылается.
func TestMapDocument_Validate_Broken(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		spoil func(d *xpm.MapDocument)
		who   string
	}{
		{"row channel", func(d *xpm.MapDocument) { d.Lanes[0].Rows[0].Channel = "mail" }, "lane patient row site: no channel mail"},
		{"node lane", func(d *xpm.MapDocument) { d.Nodes[3].Lane = "lab" }, "point 7.1: no lane lab"},
		{"node row", func(d *xpm.MapDocument) { d.Nodes[1].Row = "desk" }, "point 1: no row desk"},
		{"row of another lane", func(d *xpm.MapDocument) { d.Nodes[3].Row = "site" }, "point 7.1: no row site"},
		{"attach", func(d *xpm.MapDocument) { d.Nodes[4].Attach = "9" }, "event С2: no node 9"},
		{"node channel", func(d *xpm.MapDocument) { d.Nodes[1].Channels[1] = "mail" }, "point 1: no channel mail"},
		{"table row", func(d *xpm.MapDocument) { d.Nodes[2].Targets[1] = "9" }, "trigger Т1: no node 9"},
		{"stage", func(d *xpm.MapDocument) { d.Stages[0].From = "9" }, "stage appeal: no node 9"},
		{"link from", func(d *xpm.MapDocument) { d.Links[0].From = "9" }, "link 9→Т1: no node 9"},
		{"link to", func(d *xpm.MapDocument) { d.Links[0].To = "9" }, "link 1→9: no node 9"},
		{"link channel", func(d *xpm.MapDocument) { d.Links[0].Channel = "mail" }, "link 1→Т1: no channel mail"},
		{"zone from", func(d *xpm.MapDocument) { d.Zones[0].From = "9" }, "zone z1: no node 9"},
		{"zone to", func(d *xpm.MapDocument) { d.Zones[0].To = "9" }, "zone z1: no node 9"},
		{"zone lane", func(d *xpm.MapDocument) { d.Zones[0].Lanes = []string{"lab"} }, "zone z1: no lane lab"},
		{"corridor from", func(d *xpm.MapDocument) { d.Corridors[0].From = "9" }, "corridor k1: no node 9"},
		{"corridor to", func(d *xpm.MapDocument) { d.Corridors[0].To = "9" }, "corridor k1: no node 9"},
		{"corridor event", func(d *xpm.MapDocument) { d.Corridors[0].Event = "9" }, "corridor k1: no node 9"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := sample()
			tc.spoil(&d)
			err := d.Validate()
			require.ErrorIs(t, err, xpm.ErrBrokenReference)
			require.NotErrorIs(t, err, xpm.ErrInvalidMap)
			require.ErrorContains(t, err, tc.who)
		})
	}
}

// Порядок списков — по файлу; у дорожек его нет: он смысловой.
func TestMapDocument_Order(t *testing.T) {
	t.Parallel()
	require.Equal(t, xpm.ListOrder{
		Stages: []string{"appeal"}, Channels: []string{"web", "sms"}, Nodes: []string{"С1", "1", "Т1", "7.1", "С2"},
		Zones: []string{"z1"}, Corridors: []string{"k1"},
	}, sample().Order())
	require.Equal(t, xpm.ListOrder{
		Stages: []string{}, Channels: []string{}, Nodes: []string{}, Zones: []string{}, Corridors: []string{},
	}, xpm.MapDocument{}.Order())
}

// Адрес части — вид и id: узел — по своему виду; у линий своего адреса нет.
func TestMapDocument_Parts(t *testing.T) {
	t.Parallel()
	require.Equal(t, []xpm.Part{
		{Kind: "map", Ref: "xpm:map:clinic"},
		{Kind: "lane", Ref: "xpm:lane:clinic/patient"},
		{Kind: "lane", Ref: "xpm:lane:clinic/admin"},
		{Kind: "stage", Ref: "xpm:stage:clinic/appeal"},
		{Kind: "channel", Ref: "xpm:channel:clinic/web"},
		{Kind: "channel", Ref: "xpm:channel:clinic/sms"},
		{Kind: "event", Ref: "xpm:event:clinic/С1"},
		{Kind: "point", Ref: "xpm:point:clinic/1"},
		{Kind: "trigger", Ref: "xpm:trigger:clinic/Т1"},
		{Kind: "point", Ref: "xpm:point:clinic/7.1"},
		{Kind: "event", Ref: "xpm:event:clinic/С2"},
		{Kind: "zone", Ref: "xpm:zone:clinic/z1"},
		{Kind: "corridor", Ref: "xpm:corridor:clinic/k1"},
	}, sample().Parts("clinic"))
}
