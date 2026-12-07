package hook

// The hook's question to skein-engine: an answer is written out as it is,
// and the hook itself then reads and writes nothing. With no answer the hook
// answers as it does without an engine.

import (
	"bytes"
	"context"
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
	return event == EvSessionStart || (event == EvStop && guard == WaitAtStop)
}

// askEngine puts the event to d.Engine, for a session skein started, and is
// done when its answer has been written out, code the exit status. It gives
// the engine half of what is left before d's deadline, so the rest is there
// to answer without it. Where it is not done, d.In still holds all it held.
func askEngine(runtime, event, guard string, d *Deps) (code int, done bool) {
	if d.Engine == nil || !d.Env.Skein() || hooksOwn(event, guard) {
		return 0, false
	}
	payload, err := io.ReadAll(d.In)
	if err != nil {
		d.In = io.MultiReader(bytes.NewReader(payload), failedRead{err})
		return 0, false
	}
	d.In = bytes.NewReader(payload)
	ctx := d.ctx()
	if by, ok := ctx.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Until(by)/2)
		defer cancel()
	}
	e, id := d.Env, spool.NewID(d.Now())
	a, err := d.Engine.AskHook(ctx, spec.HookAsk{
		Contract: spec.ContractVersion, ID: id, Runtime: runtime, Event: event, Guard: guard, Payload: payload, Started: d.Now(),
		Caller: spec.HookCaller{Project: e.Project, Agent: e.Agent, Run: e.Run, StartID: e.StartID, InstanceOf: e.InstanceOf,
			Config: e.Config, LaunchContract: e.Contract, Home: e.Home, Account: e.Account, AccountBy: e.AccountBy,
			PID: e.PID, Carried: e.Carried},
	})
	if err != nil {
		d.answers(id) // the engine may have recorded it, or may yet
		return 0, false
	}
	_, _ = d.Out.Write(a.Stdout) //nolint:errcheck // a stream the runtime closed has no one left to tell
	_, _ = d.Err.Write(a.Stderr) //nolint:errcheck // the same
	return a.Exit, true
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

// A failedRead is the error a payload's read ended with, given again.
type failedRead struct{ err error }

func (f failedRead) Read([]byte) (int, error) { return 0, f.err }
