package http

import (
	"time"

	"git.stit.tech/stit-core-app/backend/internal/domain/exchange"
	"git.stit.tech/stit-core-app/backend/pkg/paging"
)

type ExchangeLoadInput struct {
	ID string `doc:"ID проекта" maxLength:"64" path:"id"`
}

type ExchangeLoadOutput struct {
	Body struct {
		Data ExchangeReportView `json:"data"`
	}
}

type ExchangeReportView struct {
	Maps []ExchangeMapLoadView `json:"maps"`
}

type ExchangeMapLoadView struct {
	Map      string                `json:"map"`
	Outcome  string                `json:"outcome"  enum:"loaded,in-base"`
	Findings []ExchangeFindingView `json:"findings"`
}

type ExchangeFindingView struct {
	Code     string `json:"code"`
	Severity string `json:"severity" enum:"error,warning,info"`
	Message  string `json:"message"`
	File     string `json:"file"`
}

func (v *ExchangeReportView) FromReport(r *exchange.LoadReport) {
	v.Maps = make([]ExchangeMapLoadView, len(r.Maps))
	for i, m := range r.Maps {
		v.Maps[i] = ExchangeMapLoadView{Map: m.Slug, Outcome: m.Outcome, Findings: make([]ExchangeFindingView, len(m.Findings))}
		for j, f := range m.Findings {
			v.Maps[i].Findings[j] = ExchangeFindingView{Code: f.Code, Severity: f.Severity, Message: f.Message, File: f.File}
		}
	}
}

type ExchangeMapsInput struct {
	ID string `doc:"ID проекта" maxLength:"64" path:"id"`
	paging.Page
}

type ExchangeMapsOutput struct {
	Body struct {
		Data  []ExchangeMapCardView `json:"data"`
		Total int                   `json:"total"`
		Page  int                   `json:"page"`
		Size  int                   `json:"size"`
	}
}

type ExchangeMapInput struct {
	ID  string `doc:"ID проекта"                        maxLength:"64"  path:"id"`
	Map string `doc:"Папка карты в docs/xpm"            maxLength:"100" path:"map" pattern:"^[a-z0-9]+(-[a-z0-9]+)*$"`
}

type ExchangeMapOutput struct {
	Body struct {
		Data ExchangeMapView `json:"data"`
	}
}

type ExchangeStampView struct {
	By string    `json:"by"`
	At time.Time `json:"at"`
}

type ExchangeFolderView struct {
	Access         string             `json:"access"                     enum:"editable,read-only"`
	ReadOnlyReason string             `json:"read_only_reason,omitempty"`
	Sync           string             `json:"sync"                       enum:"ok,behind,changed,missing"`
	Loaded         *ExchangeStampView `json:"loaded,omitempty"`
}

type ExchangeMapSummaryView struct {
	Map     string             `json:"map"`
	Ref     string             `json:"ref"`
	Name    string             `json:"name"`
	Status  string             `json:"status"  enum:"draft,stable"`
	Version int                `json:"version"`
	Folder  ExchangeFolderView `json:"folder"`
}

type ExchangeEditView struct {
	At string `json:"at" doc:"Время правки строкой, как в файле правок"`
	By string `json:"by"`
}

type ExchangeMapCardView struct {
	ExchangeMapSummaryView
	LastChange   *ExchangeEditView `json:"last_change,omitempty" doc:"Последняя правка карты; правок нет — поля нет"`
	PendingCount int               `json:"pending_count"         doc:"Сколько правок карты ждут разбора"`
}

type ExchangeOrderView struct {
	Stages    []string `json:"stages"`
	Channels  []string `json:"channels"`
	Nodes     []string `json:"nodes"`
	Zones     []string `json:"zones"`
	Corridors []string `json:"corridors"`
}

type ExchangeChangeView struct {
	N      int      `json:"n"`
	At     string   `json:"at"`
	By     string   `json:"by"`
	Action string   `json:"action"`
	State  string   `json:"state"  enum:"допущение,столкновение"`
	Refs   []string `json:"refs"`
}

type ExchangeMapView struct {
	ExchangeMapSummaryView
	Source  string               `json:"source"  doc:"Файл map.yaml как есть"`
	Content map[string]any       `json:"content" doc:"Карта по схеме слоя map.schema.json: файл map.yaml в JSON"`
	Order   ExchangeOrderView    `json:"order"`
	Pending []ExchangeChangeView `json:"pending"`
	Locked  []string             `json:"locked"`
}

func (v *ExchangeMapSummaryView) FromSummary(s exchange.MapSummary) {
	v.Map, v.Ref, v.Name, v.Status, v.Version = s.Slug, "xpm:map:"+s.Slug, s.Name, s.Status, s.Version
	v.Folder = ExchangeFolderView{Access: s.Folder.Access, ReadOnlyReason: s.Folder.ReadOnlyReason, Sync: s.Folder.Sync}
	if s.Folder.Loaded != nil {
		v.Folder.Loaded = &ExchangeStampView{By: s.Folder.Loaded.By, At: s.Folder.Loaded.At}
	}
}

func (v *ExchangeMapCardView) FromCard(c exchange.MapCard) {
	v.FromSummary(c.Summary)
	v.PendingCount = c.Pending
	if c.Last != nil {
		v.LastChange = &ExchangeEditView{At: c.Last.At, By: c.Last.By}
	}
}

func (v *ExchangeMapView) FromView(m *exchange.MapView) {
	v.FromSummary(m.Summary)
	v.Source = string(m.Source)
	v.Content = m.Tree
	v.Order = ExchangeOrderView{
		Stages: m.Order.Stages, Channels: m.Order.Channels, Nodes: m.Order.Nodes, Zones: m.Order.Zones, Corridors: m.Order.Corridors,
	}
	v.Pending = make([]ExchangeChangeView, len(m.Pending))
	for i, c := range m.Pending {
		v.Pending[i] = ExchangeChangeView{N: c.N, At: c.At, By: c.By, Action: c.Action, State: c.State, Refs: c.Refs}
	}
	v.Locked = m.Locked
}
