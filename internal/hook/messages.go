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
// through hooks.ToolBefore: the kill guard, the setup step's guard, then a call that drives the
// screen while nobody may use it (the GUI guard), then the slot.
// For a SendMessage it holds the rate, and
// holds a message to a teammate that is down for skein to wake it.
func preToolUse(in spec.Event, d Deps) {
	out, answered := hooks.ToolBefore(d.ctx(), in, d.Deps, func(in spec.Event) bool {
		if in.Tool == ToolBash {
			if why := killDenied(in.Command, d); why != "" {
				d.record(in, spec.SpoolGuardDecision, map[string]any{keyGuard: "kill", keyDecision: deny, keyReason: why, keyTool: in.Tool})
				_ = d.reply(EvPreToolUse, spec.Reply{Deny: why}) //nolint:errcheck // fails open: the roster's own rule still denies it
				return true
			}
			if why := setupDenied(in, d); why != "" {
				d.record(in, spec.SpoolGuardDecision, map[string]any{keyGuard: "setup", keyDecision: deny, keyReason: why, keyTool: in.Tool})
				_ = d.reply(EvPreToolUse, spec.Reply{Deny: why}) //nolint:errcheck // fails open: the command goes through
				return true
			}
		}
		return guiHeld(in, d)
	})
	if out != nil {
		_, _ = d.Out.Write(append(out, '\n')) //nolint:errcheck // fails open
	}
	if answered || d.alone {
		return // the messages' rate and held guards need the engine's counts; alone, they let it through
	}
	app := d.Deps
	if app.Alive == nil {
		app.Alive = proc.Alive
	}
	if reason := hooks.Messages(in, app); reason != "" {
		_ = d.reply(EvPreToolUse, spec.Reply{Deny: reason}) //nolint:errcheck // fails open
	}
}
