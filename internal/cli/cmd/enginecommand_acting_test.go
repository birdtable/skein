package cmd

import (
	"context"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Command the worker applies is its own context's and nothing else's: its
// run reads its caller there, and a round beside it, whose context carries
// none, reads no caller of its. Outside the worker a NOW line's writer is
// the session's agent.
//
// What it costs when this fails: a round's start, a note's wake, reads as
// the Command's, its ledger lines are kept as the Command's and never
// written, and the agent that wrote a log line is told it started a seat.
func TestACommandIsItsOwnContextsAlone(t *testing.T) { //nolint:paralleltest // serial: it swaps commandRuns' entry and logNowAgent, the package's own
	was := commandRuns[logNowCommand]
	t.Cleanup(func() { commandRuns[logNowCommand] = was })
	var beside, seen *acting
	var who string
	commandRuns[logNowCommand] = func(ctx context.Context, _ string, _ map[string]string) int {
		beside = commandOf(t.Context()) //nolint:contextcheck // a round's context, beside the Command's and not under it
		who, seen = logNowCaller(ctx)
		return 0
	}
	doCommand(t.Context(), "/acme/skein.toml", spec.EngineCommand{Command: logNowCommand, Caller: "builder-2", Fleet: "acme"})
	if beside != nil || who != "builder-2" || seen == nil || seen.agent != "builder-2" {
		t.Errorf("a NOW line: a round beside it reads %+v, its caller %q from %+v", beside, who, seen)
	}
	swap(t, &logNowAgent, func() string { return "e2e" })
	if who, a := logNowCaller(t.Context()); who != "e2e" || a != nil {
		t.Errorf("a NOW line outside the worker: %q %+v", who, a)
	}
}
