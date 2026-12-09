package engineclient

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.EngineReport = Client{}

// ReportTimeout is the longest the report's read may take: the engine reads
// every transcript of the span for the messages its sessions sent.
const ReportTimeout = time.Minute

// Report is what q's fleet did over its span: spec.ErrEngineNotOwned when
// the engine does not own the fleet.
func (c Client) Report(ctx context.Context, q spec.ReportAsk) ([]spec.ReportAgent, error) {
	q.Contract = spec.DoorVersion
	body, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	slow := c
	slow.timeout = ReportTimeout
	var got spec.EngineReportRows
	if err := slow.call(ctx, http.MethodPost, spec.EngineReportPath, body, &got); err != nil {
		return nil, err
	}
	if err := contract(got.Contract); err != nil {
		return nil, err
	}
	return got.Agents, nil
}
