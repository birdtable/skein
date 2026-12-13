package engineclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.EngineReport = Client{}

// ReportTimeout is the longest the report's read may take: the engine reads
// every transcript of the span for the messages its sessions sent.
const ReportTimeout = time.Minute

// Report is what q's fleet did over its span, every page of it:
// spec.ErrEngineNotOwned when the engine does not own the fleet.
func (c Client) Report(ctx context.Context, q spec.ReportAsk) ([]spec.ReportAgent, error) {
	q.Contract = spec.DoorVersion
	slow := c
	slow.timeout = ReportTimeout
	out := []spec.ReportAgent{}
	for {
		body, err := json.Marshal(q)
		if err != nil {
			return nil, err
		}
		var got spec.EngineReportRows
		if err := slow.call(ctx, http.MethodPost, spec.EngineReportPath, body, &got); err != nil {
			return nil, err
		}
		if err := contract(got.Contract); err != nil {
			return nil, err
		}
		out = append(out, got.Agents...)
		if !got.More {
			return out, nil
		}
		if len(got.Agents) == 0 {
			return nil, fmt.Errorf("skein-engine says more of %s's span follows an empty page", q.Project)
		}
		q.After = got.Agents[len(got.Agents)-1].Agent
	}
}
