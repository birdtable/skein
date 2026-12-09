package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineReport is the reader of what a fleet's agents did over a span from
// skein-engine's rows; cmd/skein wires engineclient's.
var EngineReport func(state string) spec.EngineReport //nolint:gochecknoglobals // the binary's wiring, as EngineReads

// reportSpans are what the Engine's rows say each agent of q's project did
// over its span, by agent, or why they were not read: the report's tokens,
// sessions, wakes and sent messages, never a transcript parsed here.
func reportSpans(ctx context.Context, d paths.Dirs, q spec.ReportAsk) (map[string]spec.ReportAgent, string) {
	if EngineReport == nil {
		return nil, "this build reads no Engine"
	}
	got, err := EngineReport(d.State).Report(ctx, q)
	if err != nil {
		return nil, err.Error()
	}
	out := make(map[string]spec.ReportAgent, len(got))
	for _, a := range got {
		out[a.Agent] = a
	}
	return out, ""
}
