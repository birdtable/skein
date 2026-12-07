package hook

// The hook's question to skein-engine: an answer is written out as it is,
// and the hook itself then reads and writes nothing. An engine that is up
// and says the question is not its own leaves it with the hook. With no
// answer a tool call is refused and any other event is let pass, with
// nothing written and nothing kept to send later (R9).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Engine is the engine's hook call for the machine whose folders are given,
// set by the binary; nil asks no engine.
var Engine func(paths.Dirs) spec.EngineHook //nolint:gochecknoglobals // the seam the binary wires, as ReadScreen is: hook may not import the adapter

// engineOf is d's engine: none where none is wired, or where the state
// folder is no full path, whose socket record would be read from wherever
// the session stands.
func engineOf(d paths.Dirs) spec.EngineHook {
	if Engine == nil || !filepath.IsAbs(d.State) {
		return nil
	}
	return Engine(d)
}

// hooksOwn is an event only the hook's own process answers (ErrHooksOwn).
func hooksOwn(event, guard string) bool {
	return event == EvSessionStart || event == EvFileChanged || (event == EvStop && guard == WaitAtStop)
}

// notUp is what a refused tool call says. The command is the person's to
// type: the hook starts nothing.
const notUp = "skein is not up, so this tool call is refused. A person starts it with: skein engine start"

// beforeTheDeadline is how long before the entry's own deadline the ask is
// given up, so that the hook says why once, itself.
const beforeTheDeadline = 100 * time.Millisecond

// asks is whether the event is put to the engine: one is wired, skein
// started the session, and the event is not the hook's own.
func asks(event, guard string, d Deps) bool {
	return d.Engine != nil && d.Env.Skein() && !hooksOwn(event, guard)
}

// askEngine puts the event to d.Engine and is done when it has written the
// answer out, or what unanswered says, code the exit status. It is not done
// for a question the engine says is not its own, and d.In then holds again
// all it held.
func askEngine(runtime, event, guard string, d *Deps) (code int, done bool) {
	payload, err := io.ReadAll(d.In)
	if err != nil {
		return unanswered(event, "skein could not read the runtime's event, so this tool call is refused", *d), true
	}
	d.In = bytes.NewReader(payload)
	ctx := d.ctx()
	var limit time.Duration
	var by time.Time
	if end, ok := ctx.Deadline(); ok {
		by = end.Add(-beforeTheDeadline)
		limit = max(time.Until(by), 0)
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, by)
		defer cancel()
	}
	e, id := d.Env, spool.NewID(d.Now())
	a, err := d.Engine.AskHook(ctx, spec.HookAsk{
		Contract: spec.ContractVersion, ID: id, Runtime: runtime, Event: event, Guard: guard,
		Payload: bytes.Clone(payload), Started: d.Now(), By: by,
		Caller: spec.HookCaller{Project: e.Project, Agent: e.Agent, Run: e.Run, StartID: e.StartID, InstanceOf: e.InstanceOf,
			Config: e.Config, LaunchContract: e.Contract, Home: e.Home, Account: e.Account, AccountBy: e.AccountBy,
			PID: e.PID, Carried: e.Carried},
	})
	switch {
	case errors.Is(err, spec.ErrEngineNotAsked):
		d.answers(id) // the hook's own lines are rows under the question's id
		return 0, false
	case errors.Is(err, context.DeadlineExceeded):
		return unanswered(event, late(limit), *d), true
	case errors.Is(err, spec.ErrEngineDown):
		return unanswered(event, notUp, *d), true
	case err != nil:
		return unanswered(event, fmt.Sprintf("skein-engine gave no answer, so this tool call is refused: %v", err), *d), true
	}
	_, _ = d.Out.Write(a.Stdout) //nolint:errcheck // a stream the runtime closed has no one left to tell
	_, _ = d.Err.Write(a.Stderr) //nolint:errcheck // the same
	return a.Exit, true
}

// late is what a tool call refused for an answer that did not come says.
func late(limit time.Duration) string {
	return fmt.Sprintf("%s (no answer within %s)", notUp, limit.Round(100*time.Millisecond))
}

// answers has every line d records from here take its id from the question's,
// the watchers' too: the lines of a kind are numbered in the order written, so
// the same question answered again writes the same ids.
func (d *Deps) answers(question string) {
	record := d.Record
	if question == "" || record == nil {
		return
	}
	var mu sync.Mutex
	written := map[string]int{}
	d.Record = func(dirs paths.Dirs, e spool.Event) error {
		if e.ID == "" {
			mu.Lock()
			written[e.Kind]++
			e.ID = question + "." + e.Kind + "." + strconv.Itoa(written[e.Kind])
			mu.Unlock()
		}
		return record(dirs, e)
	}
	if d.Says != nil {
		*d = d.Told(d.Says)
	}
}

// unanswered is the hook with no answer: a tool call is refused with why,
// and any other event passes, a stop among them, so no one is kept from
// typing to their agent or the agent from ending its turn.
func unanswered(event, why string, d Deps) int {
	if event != EvPreToolUse {
		return 0
	}
	return refuse(d, why)
}
