package cmd

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineReport is the reader of what a fleet's agents did over a span from
// skein-engine's rows; cmd/skein wires engineclient's.
var EngineReport func(state string) spec.EngineReport //nolint:gochecknoglobals // the binary's wiring, as EngineReads

// reportSpans are what the Engine's rows say each agent of project did from
// since to now, by agent, a note within wakeWithin of a session's start its
// wake, or why they were not read: the report's tokens,
// sessions, wakes and sent messages, never a transcript parsed here.
func reportSpans(ctx context.Context, d paths.Dirs, project string, wakeWithin time.Duration, since, now time.Time) (map[string]spec.ReportAgent, string) {
	if EngineReport == nil {
		return nil, "this build reads no Engine"
	}
	got, err := EngineReport(d.State).Report(ctx, spec.ReportAsk{Project: project, From: since, To: now, WakeWithin: wakeWithin})
	if err != nil {
		return nil, err.Error()
	}
	out := make(map[string]spec.ReportAgent, len(got))
	for _, a := range got {
		out[a.Agent] = a
	}
	return out, ""
}
