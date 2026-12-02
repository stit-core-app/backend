package http

import "git.stit.tech/stit-core-app/backend/internal/domain/exchange"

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
