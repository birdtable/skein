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
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/app/hookask"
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

// Traces reads what the Engine left in skein's state folder, set by the
// binary beside Engine; nil reads nothing.
var Traces func(state string) spec.EngineTraces //nolint:gochecknoglobals // the seam the binary wires, as Engine is

func tracesOf(d paths.Dirs) spec.EngineTraces {
	if Traces == nil || d.State == "" {
		return nil
	}
	return Traces(d.State)
}

// whyDown is the cause and the words of a refusal for an Engine that is
// down: that it stopped by itself where its last run says so, and otherwise,
// a last run that can't be read among them, only that it is down. The
// command it names is a person's to type: the hook starts nothing.
func whyDown(d Deps) (cause reasons.Token, says string) {
	if d.Traces != nil {
		if s, ran, err := d.Traces.LastStop(); err == nil && ran && s.Reason == spec.EngineStopRested {
			return reasons.CauseEngineRested, reasons.Rested(s.After)
		}
	}
	return reasons.CauseEngineDown, reasons.NotUp()
}

// hooksOwn is an event only the hook's own process answers (ErrHooksOwn).
func hooksOwn(event, guard string) bool { return hookask.Own(event, guard) }

// The sentences of a tool call refused for want of the engine's answer, each
// followed on the hook's last line by its token and retry (domain/words).
const (
	// upButSlow, with the entry's limit in seconds: the engine's lock said
	// it was up. Only the closed guards say it; the plain entry answers alone.
	upButSlow = "skein's Engine is running but didn't answer in %d s, so this tool call is refused and nothing ran. Nothing needs starting: try the call again."
	// lockUnread: no answer in time, and whether it runs was not read.
	lockUnread = "skein couldn't tell whether the Engine is running: its lock couldn't be read. Try again; if it keeps failing, tell your lead."
	// noAnswer: the hook's own limit came first.
	noAnswer = "The Engine didn't answer in time. Try again."
	// callFailed, with the error on one line, cut at failedLen: the call to
	// it failed, and not for time.
	callFailed = "The call to skein's Engine failed, so this tool call is refused and nothing ran. Try again; if it keeps failing, tell your lead. The error: %s"
	// eventUnread: the runtime's event could not be read, so nothing was asked.
	eventUnread = "skein couldn't read this tool call, so it can't let it through. Retrying won't help: tell your lead."
	// notSetUp: the engine keeps no database for the fleet on this machine.
	notSetUp = "skein isn't set up for this fleet on this machine. Retrying won't help: tell your lead."
	// restarting: the Engine held its lock but took no call for the whole
	// wait, in seconds: an install's swap or a start that outlasted it.
	restarting = "skein's Engine is restarting and didn't answer in %d s, so this tool call is refused and nothing ran. Nothing needs starting: try the call again in a minute; if it keeps failing, tell your lead."
	// hooksNotAnswered: the engine answers no hook's question, so it is of
	// a release older than the hook's.
	hooksNotAnswered = "skein's Engine doesn't answer this hook's questions, so this tool call is refused and nothing ran. It's from an older skein. Retrying won't help: tell your lead. A person restarts it with: %s"
)

// failedLen is how much of a failed call's error a refusal says, in bytes: a
// database's can carry a whole statement.
const failedLen = 300

// restartWait, restartPoll and downAgain are hookask's Waits for an Engine
// that is restarting (hookask.Waits says each), and aloneReserve what the
// plain PreToolUse entry keeps of its deadline to answer alone. Vars so a
// test can move them.
var (
	restartWait  = hookask.Default().Restart   //nolint:gochecknoglobals // a test moves it
	restartPoll  = hookask.Default().Poll      //nolint:gochecknoglobals // a test moves it
	downAgain    = hookask.Default().DownAgain //nolint:gochecknoglobals // a test moves it
	aloneReserve = hookask.Default().Reserve   //nolint:gochecknoglobals // a test moves it
)

// plainAsk is how long the plain PreToolUse entry waits for one answer
// before it answers alone (hookask.Waits' Plain).
var plainAsk = hookask.Default().Plain //nolint:gochecknoglobals // read with the vars above

// waits are the Waits the hook asks with: hookask's, as the tests moved them.
func waits() hookask.Waits {
	w := hookask.Default()
	w.Reserve, w.Restart, w.Poll, w.DownAgain, w.Plain = aloneReserve, restartWait, restartPoll, downAgain, plainAsk
	return w
}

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
	return d.Handed != nil || (d.Engine != nil && d.Env.Skein() && !hooksOwn(event, guard))
}

// askEngine puts the event to d.Engine, writes out the answer, or what
// unanswered says, and is the exit status. An ask the small hook program
// handed on (d.Handed) is not put again: its error is the one decided on.
func askEngine(runtime, event, guard string, d Deps) int {
	payload, err := io.ReadAll(d.In)
	if err != nil || (d.Handed != nil && d.Handed.Cause == hookask.CauseUnread) {
		return unanswered(event, guard, reasons.CauseEventUnread, eventUnread, nil, d)
	}
	var (
		id    string
		a     spec.HookAnswer
		began time.Time
	)
	if h := d.Handed; h != nil {
		id, err, began = h.ID, h.Err(), time.Now().Add(-h.Waited)
	} else {
		id = hooks.NewID(d.Now())
		asked := hookask.Ask(d.ctx(), d.Engine, hookask.Question{Runtime: runtime, Event: event, Guard: guard,
			Payload: payload, Env: d.Env, ID: id, Started: d.Now(), Alone: alone(event, guard)}, waits())
		a, err, began = asked.Answer, asked.Err, asked.Began
	}
	if err != nil {
		keepTurnEnd(event, payload, id, err, d)
	}
	if code, why, ok := refusedWith(err, d); ok {
		return unanswered(event, guard, code, why, payload, d)
	}
	switch {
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
		return unanswered(event, guard, reasons.CauseEngineFailed, fmt.Sprintf(callFailed, clip(strings.Join(strings.Fields(err.Error()), " "), failedLen)), payload, d)
	}
	_, _ = d.Out.Write(a.Stdout) //nolint:errcheck // a stream the runtime closed has no one left to tell
	_, _ = d.Err.Write(a.Stderr) //nolint:errcheck // the same
	return a.Exit
}

// keepTurnEnd keeps the end of a turn whose ask ended on err as an unsent
// file, under the question's ids, so an Engine that was asked and wrote it
// keeps it once; a session has one such file, written over. Without it the session's last kept event is one from inside
// the turn, and it reads working until its next prompt. A fleet that is not
// set up has no database to take it in.
func keepTurnEnd(event string, payload []byte, question string, err error, d Deps) {
	if (event != EvStop && event != EvStopFailure) || d.Read == nil || errors.Is(err, spec.ErrFleetNotSetUp) {
		return
	}
	in, rerr := d.Read(bytes.NewReader(payload))
	if rerr != nil {
		return
	}
	if d.RecordEnd != nil {
		d.Record = d.RecordEnd
	}
	d.answers(question)
	in.Kind = event
	_ = hooks.Record(d.ctx(), in, d.Deps) //nolint:errcheck // fails open (R9)
}

// refusedWith is the code and the words an ask that ended on err refuses a
// tool call with on every entry, the plain one's guards never asked: an
// Engine that is down or restarting, a fleet not set up, or an event that
// did not read. ok is false for any other error, and for none.
func refusedWith(err error, d Deps) (code reasons.Token, why string, ok bool) {
	switch {
	case errors.Is(err, hookask.ErrPayloadUnread):
		return reasons.CauseEventUnread, eventUnread, true
	case errors.Is(err, spec.ErrEngineRestarting):
		return reasons.CauseEngineRestarting, fmt.Sprintf(restarting, int(restartWait/time.Second)), true
	case errors.Is(err, spec.ErrEngineDown):
		code, why = whyDown(d)
		return code, why, true
	case errors.Is(err, spec.ErrFleetNotSetUp):
		return reasons.CauseNotSetUp, notSetUp, true
	}
	return "", "", false
}

// askBy is hookask's AskBy under the hook's waits.
func askBy(event, guard string, began, end time.Time) time.Time {
	return hookask.AskBy(event, guard, began, end, waits())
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
	d.Engine, d.Handed = nil, nil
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
	return reasons.CauseEngineFailed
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

// unanswered is the hook with no answer: a tool call is refused with why,
// after its opening, and a last line of code and its retry,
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
	return refuse(d, opening(code)+why+"\n"+words.ReasonLineOf(code))
}

// opening is what a refusal for code begins with: for an Engine that is down,
// who refused and why in a token, since a session reads it beside its tool's
// own errors, and nothing for any other.
func opening(code reasons.Token) string {
	if code == reasons.CauseEngineDown || code == reasons.CauseEngineRested {
		return fmt.Sprintf("skein-hook: refused (%s). ", code)
	}
	return ""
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
