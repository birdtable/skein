package hook

import (
	"strconv"

	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The decisions and the data keys a guard records (D11, guard.decision).
const (
	allow       = "allow"
	deny        = "deny"
	keyGuard    = "guard"
	keyDecision = "decision"
	keyReason   = "reason"
	keyTool     = "tool"
)

// run is Run's work, under the context Run gave d. A hook that only records
// exits 0 whatever went wrong (R9).
func run(runtime, event, guard string, d Deps) (code int) {
	if runtime != Runtime {
		return 0
	}
	d.Runtime = runtime
	in, err := d.readEvent()
	defer func() {
		if p := recover(); p != nil {
			code = failed(p, event, guard, in, d)
		}
	}()
	if code, ok := watcherEntry(event, guard, in, err, d); ok {
		return code
	}
	if line := d.Env.Mismatch(); line != "" && d.Env.Skein() {
		// A hook that only records fails open (R9): the event is dropped for
		// a line doctor reads, and the exit is 0. A closed guard refuses.
		d.record(in, spec.SpoolContractMismatch, map[string]any{"line": line, "brief": d.Env.Contract, "binary": strconv.Itoa(brief.Contract), "event": event})
		if guard != "" {
			return refuse(d, line)
		}
		return 0
	}
	if guard != "" {
		if event == EvPreToolUse && err == nil && d.Env.Skein() {
			// the plain entry's matcher leaves this guard's tools out: its
			// work is done here, so the call is asked once. A deny it wrote
			// is the call's answer; the guard is not asked.
			if code, _, denied := toolBefore(in, d); denied {
				return code
			}
		}
		return runGuard(guard, in, err, d)
	}
	if err != nil || !d.Env.Skein() {
		return 0
	}
	switch event {
	case EvSessionStart:
		sessionStart(in, d)
		return 0
	case EvPreToolUse:
		return preToolUse(in, d)
	case EvFileChanged:
		return fileChanged(in, d)
	}
	if event == EvPostToolUse {
		clearOutput(in, d) // before the record: a slow write never holds the answer
	}
	// The line every other event leaves is the first thing it does, before
	// the block or the focus a Stop or a prompt may add; a failed write
	// never stops the answer (R9).
	ev := in
	ev.Kind = event
	_ = hooks.Record(d.ctx(), ev, d.Deps) //nolint:errcheck // fails open (R9)
	switch event {
	case EvStop:
		stopBlock(in, d)
	case EvPermissionRequest:
		return permissionRequest(in, d)
	}
	switch event {
	case EvUserPromptExpansion:
		focusSaid(in, d)
	case EvUserPromptSubmit:
		reachedInFocus(in, d)
	}
	return 0
}

// watcherEntry is the two entries that only wake or wait, and whether event
// and guard are one of them: each returns 0 for a session skein did not
// start, a print session or a mismatched contract (the first entry records
// that, R9).
func watcherEntry(event, guard string, in spec.Event, err error, d Deps) (int, bool) {
	wake, wait := event == EvSessionStart && guard == WakeAtBind, event == EvStop && guard == WaitAtStop
	switch {
	case !wake && !wait:
		return 0, false
	case err != nil || !d.Env.Skein() || d.Env.Mismatch() != "":
		return 0, true
	}
	switch {
	case in.PrintMode:
		return 0, true // a wake's one turn ends without reading it; a wait would not let a print session end
	case wake:
		return wakeWatchers(in, d), true
	}
	return waitAtStop(in, d), true
}

// A verdict is a guard's answer: deny with a reason, or let it through,
// and whether the command was one the guard holds at all.
type verdict struct {
	deny   bool
	reason string
	held   bool // a gated command or a question in a guarded phase: recorded either way
}

// refuse denies a closed guard's entry with reason, as a guard's own deny does.
func refuse(d Deps, reason string) int {
	return d.denyWith(reason)
}

// runGuard runs a closed guard through app/hooks, which reads, decides and
// records, and prints its refusal. Anything it could not read denies.
func runGuard(guard string, in spec.Event, perr error, d Deps) int {
	d.Ctx = d.ctx()
	r := hooks.Guard(guard, in, perr, d.Deps)
	if r.Deny != "" {
		return d.denyWith(r.Deny)
	}
	return 0
}

// permissionRequest answers a permission dialog the runtime is about to
// show: refused with the reason the agent reads in a phase nobody watches,
// left to its person in any other. A refusal that cannot be written is
// exit 2, which the runtime reads as a deny too; a hook that fails shows
// the dialog (R9).
func permissionRequest(in spec.Event, d Deps) int {
	d.Ctx = d.ctx()
	r := hooks.Permit(in, d.Deps)
	if r.Deny == "" {
		return 0
	}
	if err := d.reply(EvPermissionRequest, r); err != nil {
		return DenyTo(nil, d.Out, d.Err, r.Deny)
	}
	return 0
}

// clearOutput answers a finished tool call with its output as the project's
// [rules.redact] clears it, when a rule fires. It fails open (R9): a clearing
// that cannot be decided or written leaves the output as the tool gave it.
func clearOutput(in spec.Event, d Deps) {
	d.Ctx = d.ctx()
	r := hooks.ClearOutput(in, d.Deps)
	if r.ToolOutput == nil {
		return
	}
	if err := d.reply(EvPostToolUse, r); err != nil {
		d.record(in, spec.SpoolGuardUnread, map[string]any{keyReason: "the output was not cleared: " + err.Error(), keyTool: in.Tool})
	}
}
