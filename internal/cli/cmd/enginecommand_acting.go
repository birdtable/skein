package cmd

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/environ"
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

// carried is the Command ctx carries, nil for none.
func carried(ctx context.Context) *acting {
	a, _ := ctx.Value(actingKey{}).(*acting) //nolint:errcheck // no Command is nil
	return a
}

// commandOf is the Command the work of ctx applies, nil where it applies
// none: the one ctx carries, else the process's (act).
func commandOf(ctx context.Context) *acting {
	if a := carried(ctx); a != nil {
		return a
	}
	return act.Load()
}

// errNoCaller is a command, in a process of several fleets, whose context
// names no caller.
var errNoCaller = errors.New("skein can't tell who asked for this, so nothing was done: the work carries no command's caller")

// asker is who runs the command of ctx, and the project they are an agent
// of, "" for a person: the caller of the Command ctx carries, else this
// process's own session. In a process of several fleets there is no such
// session, and a context with no Command is errNoCaller, never a person.
func asker(ctx context.Context) (project, agent string, err error) {
	if a := carried(ctx); a != nil {
		return a.project, a.agent, nil
	}
	if environ.Several() {
		return "", "", errNoCaller
	}
	return projectEnv(), agentEnv(), nil
}

// logNowCaller is who writes a NOW line, with the Command's acting where the
// worker applies one: the caller it names; else the session's agent and nil.
func logNowCaller(ctx context.Context) (string, *acting) {
	if a := carried(ctx); a != nil {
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
