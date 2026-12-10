package hook

// The hook's question to skein-engine: an answer is written out as it is,
// and the hook itself then reads and writes nothing. With no answer, an
// engine that says the question is not its own included, a tool call is
// refused and any other event is let pass (R9), with one exception. While the
// engine is up but slow, the plain PreToolUse entry answers alone: its guards
// all fail open, so it decides from local files what it can (the kill guard,
// the GUI guard, the heavy-job slot), lets through what needs the engine's
// counts (the messages' rate and held guards), and keeps its records as
// unsent files under the question's ids, which the engine takes in later.
// The gate and ask entries never answer alone: a push or an answer past them
// cannot be taken back.

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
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

// upButSlow is what a guarded tool call refused while the engine is up says,
// with the entry's own limit in seconds: nothing needs starting.
const upButSlow = "skein's Engine is running but didn't answer in %d s, so this tool call is refused and nothing ran. Nothing needs starting: try the call again."

// noAnswer is a guarded tool call refused where whether the engine is up
// could not be read: it says neither.
const noAnswer = "skein's Engine didn't answer in %d s, and whether it is running couldn't be read, so this tool call is refused and nothing ran. Try the call again."

// beforeTheDeadline is how long before the entry's own deadline the ask is
// given up, so that the hook says why once, itself.
const beforeTheDeadline = 100 * time.Millisecond

// aloneReserve is what the plain PreToolUse entry keeps of its deadline to
// answer alone once the engine has not answered. A var so a test can move it.
var aloneReserve = 500 * time.Millisecond //nolint:gochecknoglobals // a test moves it

// keyAlone is the data key each record of a question answered alone carries:
// how long, in milliseconds, the engine was waited for.
const keyAlone = "answered_alone_ms"

// alone is whether the entry for event and guard answers alone when the
// engine is up and slow: the plain PreToolUse entry only.
func alone(event, guard string) bool { return event == EvPreToolUse && guard == "" }

// asks is whether the event is put to the engine: one is wired, skein
// started the session, and the event is not the hook's own.
func asks(event, guard string, d Deps) bool {
	return d.Engine != nil && d.Env.Skein() && !hooksOwn(event, guard)
}

// askEngine puts the event to d.Engine, writes out the answer, or what
// unanswered says, and is the exit status.
func askEngine(runtime, event, guard string, d Deps) int {
	payload, err := io.ReadAll(d.In)
	if err != nil {
		return unanswered(event, guard, codeEventUnread, "skein could not read the runtime's event, so this tool call is refused", nil, d)
	}
	ctx := d.ctx()
	began := time.Now()
	var by time.Time
	if end, ok := ctx.Deadline(); ok {
		keep := beforeTheDeadline
		if alone(event, guard) {
			keep = aloneReserve
		}
		by = end.Add(-keep)
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, by)
		defer cancel()
	}
	e, id := d.Env, hooks.NewID(d.Now())
	a, err := d.Engine.AskHook(ctx, spec.HookAsk{
		Contract: spec.DoorVersion, ID: id, Runtime: runtime, Event: event, Guard: guard,
		Payload: bytes.Clone(payload), Started: d.Now(), By: by,
		Caller: spec.HookCaller{Project: e.Project, Agent: e.Agent, Run: e.Run, StartID: e.StartID, InstanceOf: e.InstanceOf,
			Config: e.Config, LaunchContract: e.Contract, Home: e.Home, Account: e.Account, AccountBy: e.AccountBy,
			PID: e.PID, Carried: e.Carried},
	})
	switch {
	case errors.Is(err, spec.ErrEngineDown):
		return unanswered(event, guard, codeDown, reasons.NotUp(), payload, d) // the command is a person's to type: the hook starts nothing
	case errors.Is(err, spec.ErrEngineSlow) || errors.Is(err, context.DeadlineExceeded):
		if alone(event, guard) {
			return answerAlone(runtime, event, payload, id, time.Since(began), d)
		}
		code := codeUnread
		if errors.Is(err, spec.ErrEngineSlow) {
			code = codeSlow
		}
		return unanswered(event, guard, code, slowLine(err, budgetOf(event, guard)), payload, d)
	case errors.Is(err, spec.ErrDoorMismatch):
		return unanswered(event, guard, codeDoor, err.Error()+", so this tool call is refused", payload, d)
	case errors.Is(err, spec.ErrEngineNotAsked):
		return unanswered(event, guard, codeNotAsked, fmt.Sprintf("skein-engine gave no answer, so this tool call is refused: %v", err), payload, d)
	case err != nil:
		return unanswered(event, guard, codeNoAnswer, fmt.Sprintf("skein-engine gave no answer, so this tool call is refused: %v", err), payload, d)
	}
	_, _ = d.Out.Write(a.Stdout) //nolint:errcheck // a stream the runtime closed has no one left to tell
	_, _ = d.Err.Write(a.Stderr) //nolint:errcheck // the same
	return a.Exit
}

// slowLine is what a guarded tool call refused for an answer that did not
// come says, with the entry's limit of budget seconds: up but slow where the
// engine's lock said it was up, and neither where that could not be read.
func slowLine(err error, budget int) string {
	if errors.Is(err, spec.ErrEngineSlow) {
		return fmt.Sprintf(upButSlow, budget)
	}
	return fmt.Sprintf(noAnswer, budget)
}

// answerAlone is the plain PreToolUse entry's answer, given by the hook's own
// process once the engine, up but slow, gave none after waited: the guards it
// can decide from local files, and the step's record kept as unsent files
// under the question's ids, each marked with how long the engine was waited
// for, which the engine takes in once.
func answerAlone(runtime, event string, payload []byte, question string, waited time.Duration, d Deps) int {
	d.In = bytes.NewReader(payload)
	d.Engine = nil
	d.alone = true
	d.answers(question)
	d.Record = markedAlone(d.Record, waited)
	return run(runtime, event, "", d)
}

// markedAlone is record with each event's data carrying keyAlone, waited in
// milliseconds; nil where record is.
func markedAlone(record func(paths.Dirs, spec.SpoolEvent) error, waited time.Duration) func(paths.Dirs, spec.SpoolEvent) error {
	if record == nil {
		return nil
	}
	ms := waited.Milliseconds()
	return func(dirs paths.Dirs, e spec.SpoolEvent) error {
		data := make(map[string]any, len(e.Data)+1)
		maps.Copy(data, e.Data)
		data[keyAlone] = ms
		e.Data = data
		return record(dirs, e)
	}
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
	d.Record = func(dirs paths.Dirs, e spec.SpoolEvent) error {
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

// The reason codes of a tool call refused for want of the engine's answer,
// under the guard name "engine". No guard decided these, so they are the
// hook's own and stand outside the guards' closed list (kernel/reasons):
// each says what the engine was when the call was refused, so refusals
// while it was down or slow can be counted.
const (
	guardEngine     = "engine"
	keyCode         = "reason_code"
	keyEntry        = "entry"
	codeDown        = "engine.down"         // nothing holds its lock: it does not run
	codeSlow        = "engine.slow"         // it holds its lock and gave no answer in time
	codeUnread      = "engine.unread"       // no answer in time, and whether it runs was not read
	codeDoor        = "engine.door"         // it speaks another door number
	codeNotAsked    = "engine.not_asked"    // it said the question is not its own
	codeNoAnswer    = "engine.no_answer"    // the call failed some other way
	codeEventUnread = "engine.event_unread" // the runtime's event could not be read, so nothing was asked
)

// unanswered is the hook with no answer: a tool call is refused with why,
// and any other event passes, a stop among them, so no one is kept from
// typing to their agent or the agent from ending its turn. A refused tool
// call keeps one unsent guard.decision line, the guard "engine", the deny,
// code, the entry it came through and why, which the engine takes in once
// it answers. payload is the runtime's event, nil where it was not read.
func unanswered(event, guard, code, why string, payload []byte, d Deps) int {
	if event != EvPreToolUse {
		return 0
	}
	refused(guard, code, why, payload, d)
	return refuse(d, why)
}

// refused keeps the line a tool call refused with code leaves: through the
// hook's own record, kept unsent, never sent to the engine that did not
// answer. An event that does not read is recorded with what the
// environment says alone.
func refused(guard, code, why string, payload []byte, d Deps) {
	var in spec.Event
	if payload != nil && d.Read != nil {
		if ev, err := d.Read(bytes.NewReader(payload)); err == nil {
			in = ev
		}
	}
	d.record(in, spec.SpoolGuardDecision, map[string]any{keyGuard: guardEngine, keyDecision: deny, keyCode: code, keyReason: why,
		keyTool: in.Tool, keyEntry: cmp.Or(guard, "plain")})
}
