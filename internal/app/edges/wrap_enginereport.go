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
func (w engineReportEdge) Report(ctx context.Context, q spec.ReportAsk) ([]spec.ReportAgent, error) {
	return recorded(ctx, w.r, w.adapter, "report", q.Project, func() ([]spec.ReportAgent, error) { return w.report.Report(ctx, q) })
}
