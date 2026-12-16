package hook

// The hook's question to skein-engine: an answer is written out as it is,
// and the hook itself then reads and writes nothing. A slow Engine is not a
// down one. With no answer in time, an engine that says the question is not
// its own or speaks another door's number included, the plain PreToolUse
// entry answers alone: its guards all fail open, so it decides from local
// files what it can (the kill guard, the GUI guard, the heavy-job slot),
// lets through what needs the engine's counts (the messages' rate and held
// guards), and keeps its records as unsent files under the question's ids,
// marked with why, which the engine takes in later. Only the entries that
// need the Engine (needsTheEngine: the closed guards, gate and ask) refuse
// then, since a push or an answer past them cannot be taken back; any other
// event passes (R9). An Engine that is down, a fleet it keeps no database
// for and an event that can't be read refuse every tool call. An Engine that
// is restarting (its lock held while its socket takes no call) is asked
// again, up to restartWait from the call's start, before a tool call is
// refused, and the refusal then says it is restarting, not stopped.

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
	"github.com/birdtable/skein/internal/domain/words"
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

// The sentences of a tool call refused for want of the engine's answer, each
// followed on the hook's last line by its token and retry (domain/words).
const (
	// upButSlow, with the entry's limit in seconds: the engine's lock said
	// it was up. Only the closed guards say it; the plain entry answers alone.
	upButSlow = "skein's Engine is running but didn't answer in %d s, so this tool call is refused and nothing ran. Nothing needs starting: try the call again."
	// lockUnread: no answer in time, and whether it runs was not read.
	lockUnread = "skein couldn't tell whether the Engine is running: its lock couldn't be read. Try again; if it keeps failing, tell your lead."
	// noAnswer: the call to it failed some other way, or the hook's own
	// limit came first.
	noAnswer = "The Engine didn't answer in time. Try again."
	// eventUnread: the runtime's event could not be read, so nothing was asked.
	eventUnread = "skein couldn't read this tool call, so it can't let it through. Retrying won't help: tell your lead."
	// notSetUp: the engine keeps no database for the fleet on this machine.
	notSetUp = "skein isn't set up for this fleet on this machine. Retrying won't help: tell your lead."
	// restarting: the Engine held its lock but took no call for the whole
	// wait, in seconds: an install's swap or a start that outlasted it.
	restarting = "skein's Engine is restarting and didn't answer in %d s, so this tool call is refused and nothing ran. Nothing needs starting: try the call again in a minute; if it keeps failing, tell your lead."
	// hooksNotAnswered: the engine answers no hook's question, so it is of
	// a release older than the hook's.
	hooksNotAnswered = "skein's Engine doesn't answer this hook's questions, so this tool call is refused and nothing ran. It's from an older skein. Retrying won't help: tell your lead. A person restarts it with: %s --apply"
)

// restartWait is how long from the call's start a tool call waits for an
// Engine that is restarting before it is refused; restartPoll is how often
// it asks again meanwhile, and downAgain how long after a first down it
// asks once more, so the moment between one Engine's let-go of its lock
// and the next one's take is not read as stopped. Vars so a test can move
// them.
var (
	restartWait = 10 * time.Second       //nolint:gochecknoglobals // a test moves it
	restartPoll = 250 * time.Millisecond //nolint:gochecknoglobals // a test moves it
	downAgain   = 500 * time.Millisecond //nolint:gochecknoglobals // a test moves it
)

// plainAsk is how long the plain PreToolUse entry waits for one answer
// before it answers alone: the record entry's 2 s less its margin and the
// reserve to answer alone, the window it had before its budget held a
// restart's wait.
const plainAsk = time.Second

// beforeTheDeadline is how long before the entry's own deadline the ask is
// given up, so that the hook says why once, itself.
const beforeTheDeadline = 100 * time.Millisecond

// aloneReserve is what the plain PreToolUse entry keeps of its deadline to
// answer alone once the engine has not answered. A var so a test can move it.
var aloneReserve = 500 * time.Millisecond //nolint:gochecknoglobals // a test moves it

// keyAlone is the data key each record of a question answered alone carries:
// how long, in milliseconds, the engine was waited for.
const keyAlone = spec.KeyAnsweredAlone

// alone is whether the entry for event and guard answers alone when the
// engine is up but gives no answer in time: every tool call's entry that
// does not need the Engine.
func alone(event, guard string) bool { return event == EvPreToolUse && !needsTheEngine(event, guard) }

// needsTheEngine is the named list of the entries that refuse a tool call
// the Engine did not answer in time: the closed guards (Closed, the Closed
// kind of guard.Tools: gate and ask), past which a push or an answer cannot
// be taken back. A guard added to that list refuses too; one not on it
// passes.
func needsTheEngine(event, guard string) bool {
	_, closed := Closed[guard]
	return event == EvPreToolUse && closed
}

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
		return unanswered(event, guard, reasons.CauseEventUnread, eventUnread, nil, d)
	}
	ctx := d.ctx()
	began := time.Now()
	var by, end time.Time
	if dl, ok := ctx.Deadline(); ok {
		keep := beforeTheDeadline
		if alone(event, guard) {
			keep = aloneReserve
		}
		end = dl.Add(-keep)
		by = askBy(event, guard, began, end)
	}
	e, id := d.Env, hooks.NewID(d.Now())
	ask := spec.HookAsk{
		Contract: spec.DoorVersion, ID: id, Runtime: runtime, Event: event, Guard: guard,
		Payload: bytes.Clone(payload), Started: d.Now(), By: by,
		Caller: spec.HookCaller{Project: e.Project, Agent: e.Agent, Run: e.Run, StartID: e.StartID, InstanceOf: e.InstanceOf,
			Config: e.Config, LaunchContract: e.Contract, Home: e.Home, Account: e.Account, AccountBy: e.AccountBy,
			PID: e.PID, Carried: e.Carried},
	}
	a, err := askOnce(ctx, d.Engine, ask)
	if event == EvPreToolUse {
		a, err = throughARestart(ctx, d.Engine, ask, a, err, earliest(end, began.Add(restartWait)))
	}
	switch {
	case errors.Is(err, spec.ErrEngineRestarting):
		return unanswered(event, guard, reasons.CauseEngineRestarting, fmt.Sprintf(restarting, int(restartWait/time.Second)), payload, d)
	case errors.Is(err, spec.ErrEngineDown):
		return unanswered(event, guard, reasons.CauseEngineDown, reasons.NotUp(), payload, d) // the command is a person's to type: the hook starts nothing
	case errors.Is(err, spec.ErrFleetNotSetUp):
		return unanswered(event, guard, reasons.CauseNotSetUp, notSetUp, payload, d)
	case err != nil && alone(event, guard):
		return answerAlone(runtime, event, payload, unasked{id, time.Since(began), causeOf(err)}, d)
	case errors.Is(err, spec.ErrEngineSlow) || errors.Is(err, context.DeadlineExceeded):
		if errors.Is(err, spec.ErrEngineSlow) {
			return unanswered(event, guard, reasons.CauseEngineSlow, fmt.Sprintf(upButSlow, budgetOf(event, guard)), payload, d)
		}
		return unanswered(event, guard, reasons.CauseEngineUnread, lockUnread, payload, d)
	case errors.Is(err, spec.ErrDoorMismatch):
		return unanswered(event, guard, reasons.CauseDoorMismatch, err.Error()+", so this tool call is refused", payload, d)
	case errors.Is(err, spec.ErrEngineNotAsked):
		return unanswered(event, guard, reasons.CauseDoorMismatch, fmt.Sprintf(hooksNotAnswered, reasons.RestartEngine()), payload, d)
	case err != nil:
		return unanswered(event, guard, reasons.CauseEngineSlow, noAnswer, payload, d)
	}
	_, _ = d.Out.Write(a.Stdout) //nolint:errcheck // a stream the runtime closed has no one left to tell
	_, _ = d.Err.Write(a.Stderr) //nolint:errcheck // the same
	return a.Exit
}

// askBy is when the first ask of the entry for event and guard gives up,
// for a call that began at began and must end by end: the plain PreToolUse
// entry keeps the record entry's window, so a slow Engine is answered alone
// as soon as before though the entry's budget holds a restart's wait; any
// other entry asks until end. Zero where end is.
func askBy(event, guard string, began, end time.Time) time.Time {
	if end.IsZero() || event != EvPreToolUse || guard != "" {
		return end
	}
	return earliest(end, began.Add(plainAsk))
}

// askOnce is ask put to engine once, given up at ask.By where it is set.
func askOnce(ctx context.Context, engine spec.EngineHook, ask spec.HookAsk) (spec.HookAnswer, error) {
	if !ask.By.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, ask.By)
		defer cancel()
	}
	return engine.AskHook(ctx, ask)
}

// throughARestart is a and err, the first ask's, or the answer of an Engine
// that came back by until: one that is restarting is asked again every
// restartPoll, and one that is down is asked once more after downAgain,
// at the first down and at the first after each restarting, since an
// install's swap leaves a moment when no Engine holds the lock. Each ask
// again gives up by its own window from the moment it is put. What it
// returns past until is the last ask's: still restarting, down, or the
// answer.
func throughARestart(ctx context.Context, engine spec.EngineHook, ask spec.HookAsk, a spec.HookAnswer, err error, until time.Time) (spec.HookAnswer, error) {
	again := true
	for errors.Is(err, spec.ErrEngineDown) {
		pause := restartPoll
		if errors.Is(err, spec.ErrEngineRestarting) {
			again = true
		} else {
			if !again {
				break
			}
			again, pause = false, downAgain
		}
		if until.IsZero() || !time.Now().Add(pause).Before(until) {
			break
		}
		select {
		case <-ctx.Done():
			return a, err
		case <-time.After(pause):
		}
		now := time.Now()
		ask.By = askBy(ask.Event, ask.Guard, now, until)
		a, err = askOnce(ctx, engine, ask)
	}
	return a, err
}

// earliest is the earlier of a and b, the one that is not zero where one is.
func earliest(a, b time.Time) time.Time {
	if a.IsZero() || (!b.IsZero() && b.Before(a)) {
		return b
	}
	return a
}

// unasked is a question the engine gave no answer: its id, how long it was
// waited for, and the token of why.
type unasked struct {
	question string
	waited   time.Duration
	code     reasons.Token
}

// answerAlone is the plain PreToolUse entry's answer to q, given by the
// hook's own process once the engine gave none: the guards it can decide
// from local files, and the step's record kept as unsent files under the
// question's ids, each marked with how long the engine was waited for and
// why, which the engine takes in once. No line says the engine allowed it
// (R5).
func answerAlone(runtime, event string, payload []byte, q unasked, d Deps) int {
	d.In = bytes.NewReader(payload)
	d.Engine = nil
	d.alone = true
	d.answers(q.question)
	d.Record = markedAlone(d.Record, q.waited, q.code)
	return run(runtime, event, "", d)
}

// markedAlone is record with each event's data carrying keyAlone, waited in
// milliseconds, and keyCode, code; nil where record is.
func markedAlone(record func(paths.Dirs, spec.SpoolEvent) error, waited time.Duration, code reasons.Token) func(paths.Dirs, spec.SpoolEvent) error {
	if record == nil {
		return nil
	}
	ms := waited.Milliseconds()
	return func(dirs paths.Dirs, e spec.SpoolEvent) error {
		data := make(map[string]any, len(e.Data)+2)
		maps.Copy(data, e.Data)
		data[keyAlone], data[keyCode] = ms, string(code)
		e.Data = data
		return record(dirs, e)
	}
}

// causeOf is the token of why the engine gave no answer, for a question the
// plain entry answered alone.
func causeOf(err error) reasons.Token {
	switch {
	case errors.Is(err, spec.ErrEngineSlow):
		return reasons.CauseEngineSlow
	case errors.Is(err, spec.ErrDoorMismatch), errors.Is(err, spec.ErrEngineNotAsked):
		return reasons.CauseDoorMismatch
	case errors.Is(err, context.DeadlineExceeded):
		return reasons.CauseEngineUnread
	}
	return reasons.CauseEngineSlow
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

// The record of a tool call refused for want of the engine's answer: the
// guard name "engine", since no guard decided it, and the refusal's token
// (kernel/reasons) under keyCode, so refusals while it was down or slow can
// be counted. The tokens stand outside the guards' closed list.
const (
	guardEngine = spec.GuardEngine
	keyCode     = spec.KeyReasonCode
	keyEntry    = spec.KeyEntry
)

// unanswered is the hook with no answer: a tool call is refused with why
// and a last line of code and its retry,
// and any other event passes, a stop among them, so no one is kept from
// typing to their agent or the agent from ending its turn. A refused tool
// call keeps one unsent guard.decision line, the guard "engine", the deny,
// code, the entry it came through and why, which the engine takes in once
// it answers. payload is the runtime's event, nil where it was not read.
func unanswered(event, guard string, code reasons.Token, why string, payload []byte, d Deps) int {
	if event != EvPreToolUse {
		return 0
	}
	refused(guard, code, why, payload, d)
	return refuse(d, why+"\n"+words.ReasonLineOf(code))
}

// refused keeps the line a tool call refused with code leaves: through the
// hook's own record, kept unsent, never sent to the engine that did not
// answer. An event that does not read is recorded with what the
// environment says alone.
func refused(guard string, code reasons.Token, why string, payload []byte, d Deps) {
	var in spec.Event
	if payload != nil && d.Read != nil {
		if ev, err := d.Read(bytes.NewReader(payload)); err == nil {
			in = ev
		}
	}
	d.record(in, spec.SpoolGuardDecision, map[string]any{keyGuard: guardEngine, keyDecision: deny, keyCode: string(code), keyReason: why,
		keyTool: in.Tool, keyEntry: cmp.Or(guard, "plain")})
}
