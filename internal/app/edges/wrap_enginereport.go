package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapEngineReport records each read of a fleet's span through report.
func WrapEngineReport(report spec.EngineReport, r *Recorder, l Link) (spec.EngineReport, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return engineReportEdge{report: report, r: r, adapter: l.Adapter}, nil
}

type engineReportEdge struct {
	report  spec.EngineReport
	r       *Recorder
	adapter string
}

// Report is spec.EngineReport's Report, recorded.
//
//nolint:dupl // one recorded call a method, as every edge here
func (w engineReportEdge) Report(ctx context.Context, q spec.ReportAsk) ([]spec.ReportAgent, error) {
	var out []spec.ReportAgent
	err := w.r.CallContext(ctx, w.adapter, "report", q.Project, func() (Sent, error) {
		var err error
		out, err = w.report.Report(ctx, q)
		return Sent{}, err
	})
	return out, err
}
