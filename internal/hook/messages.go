package hook

// The edge of a PreToolUse: the guards that read the shell and the screen,
// and the process table a SendMessage's held guard reads through. The
// SendMessage's rate and held guards are app/hooks.Messages (#946).

import (
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// MessageText is how much of a sent message the spool keeps on its line.
const MessageText = hooks.MessageText

// preToolUse records the step and asks the guards and the job slot
// (toolBefore). For a SendMessage it holds the rate, and holds a message to
// a teammate that is down for skein to wake it. It returns the exit status.
func preToolUse(in spec.Event, d Deps) int {
	code, answered, _ := toolBefore(in, d)
	if answered || d.alone {
		return code // the messages' rate and held guards need the engine's counts; alone, they let it through
	}
	app := d.Deps
	if app.Alive == nil {
		app.Alive = proc.Alive
	}
	if reason := hooks.Messages(in, app); reason != "" {
		_ = d.reply(EvPreToolUse, spec.Reply{Deny: reason}) //nolint:errcheck // fails open
	}
	return code
}

// toolBefore is the plain PreToolUse entry's work on a step, which a closed
// guard's entry does too for the tools it alone is asked about (the plain
// entry's matcher leaves them out, so each call is asked once): it records
// the step and asks, through hooks.ToolBefore, a shell line's ends
// (lineEndsDeny) and whether it can be read (unreadDeny), then the kill
// guard, then a call that drives the screen while nobody may use it (the GUI
// guard), then the slot. It says whether the call is answered, which nothing after the slot
// asks about, and whether it was denied, its deny written; code is the exit
// status, not 0 only for a refused line whose deny could not be written.
func toolBefore(in spec.Event, d Deps) (code int, answered, denied bool) {
	out, answered := hooks.ToolBefore(d.ctx(), in, d.Deps, func(in spec.Event) bool {
		refused := func(guard, why, kept string) bool {
			d.record(in, spec.SpoolGuardDecision, map[string]any{keyGuard: guard, keyDecision: deny, keyReason: kept, keyTool: in.Tool})
			code, denied = d.denyWith(why), true
			return true
		}
		if why := lineEndsDeny(in); why != "" {
			return refused("line-ends", why, why)
		}
		if why := unreadDeny(in); why != "" {
			return refused("unread-line", why, unreadLine)
		}
		if in.Tool == ToolBash {
			if why := killDenied(in.Command, d); why != "" {
				d.record(in, spec.SpoolGuardDecision, map[string]any{keyGuard: "kill", keyDecision: deny, keyReason: why, keyTool: in.Tool})
				_ = d.reply(EvPreToolUse, spec.Reply{Deny: why}) //nolint:errcheck // fails open: the roster's own rule still denies it
				denied = true
				return true
			}
		}
		denied = guiHeld(in, d)
		return denied
	})
	if out != nil {
		_, _ = d.Out.Write(append(out, '\n')) //nolint:errcheck // fails open
		denied = true
	}
	return code, answered, denied
}
