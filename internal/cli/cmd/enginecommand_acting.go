package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// actingKey holds a Command's acting in the context its run is handed.
type actingKey struct{}

// bindActing makes a, command's acting, the process's while it runs (act),
// and is what undoes it. A NOW line's is never the process's: it takes no
// fleet turn, so it runs beside the worker's rounds, and a round that read
// it took the line's caller for its own and kept its ledger lines as the
// line's, unwritten: a start the round made read as the NOW line's. Its
// run reads it from its context alone (logNowCaller).
func bindActing(command string, a *acting) func() {
	if command == logNowCommand {
		return func() {}
	}
	act.Store(a)
	return func() { act.Store(nil) }
}

// logNowCaller is who writes a NOW line, with the Command's acting where the
// worker applies one: the caller it names; else the session's agent and nil.
func logNowCaller(ctx context.Context) (string, *acting) {
	if a, ok := ctx.Value(actingKey{}).(*acting); ok && a != nil {
		return a.agent, a
	}
	return logNowAgent(), nil
}

// closedTo is closed for a NOW line's run: its words reach w, its Command's
// acting where the worker runs it, and never the process's, which is a
// round's while one runs beside the line.
func closedTo(w *acting, e ui.Ending) int {
	if w != nil {
		w.mu.Lock()
		w.told = append(w.told, spec.EngineAction{Action: closingMark + e.Word(), Outcome: spec.EngineActionDone, Reason: e.What() + "\n" + e.Next()})
		w.mu.Unlock()
	}
	return ui.End(e)
}
