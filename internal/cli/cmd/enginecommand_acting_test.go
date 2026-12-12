package cmd

import (
	"context"
	"testing"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A NOW line the worker applies reads its caller from its own context, and
// the process's acting stays empty while it runs: it takes no fleet turn,
// so a round of the worker runs beside it, and that round reads no caller
// of the line's and writes its own ledger lines. Any other Command is the
// process's while it runs, as before, and none is after.
//
// What it costs when this fails: a round's start, a note's wake, reads as
// the NOW line's, its ledger lines are kept as the line's and never written,
// and the agent that wrote a log line is told it started a seat.
func TestANowLineIsNeverTheProcesssCommandWhileItRuns(t *testing.T) { //nolint:paralleltest // serial: it swaps commandRuns' entries and logNowAgent, and reads act, the package's own
	for _, name := range []string{logNowCommand, names.Release} {
		was := commandRuns[name]
		t.Cleanup(func() { commandRuns[name] = was })
	}
	var during, seen *acting
	var who string
	commandRuns[logNowCommand] = func(ctx context.Context, _ string, _ map[string]string) int {
		during = act.Load()
		who, seen = logNowCaller(ctx)
		return 0
	}
	commandRuns[names.Release] = func(context.Context, string, map[string]string) int {
		during = act.Load()
		return 0
	}
	doCommand(t.Context(), "/acme/skein.toml", spec.EngineCommand{Command: logNowCommand, Caller: "builder-2", Fleet: "acme"})
	if during != nil || who != "builder-2" || seen == nil || seen.agent != "builder-2" {
		t.Errorf("a NOW line: the process's acting %+v, its caller %q from %+v", during, who, seen)
	}
	doCommand(t.Context(), "/acme/skein.toml", spec.EngineCommand{Command: names.Release, Caller: "hub", Fleet: "acme"})
	if during == nil || during.agent != "hub" || act.Load() != nil {
		t.Errorf("a release: the process's acting %+v while it ran, %+v after", during, act.Load())
	}
	swap(t, &logNowAgent, func() string { return "e2e" })
	if who, a := logNowCaller(t.Context()); who != "e2e" || a != nil {
		t.Errorf("a NOW line outside the worker: %q %+v", who, a)
	}
}
