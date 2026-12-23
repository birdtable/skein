package hook

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// measured is the decision the spool records for a call measure mode let
// through that it would have held: its count per agent is the GUI guard's
// cost, read before it holds anything.
const measured = "measure"

// GuardGUI is the GUI guard's name in the spool. It runs inside the
// PreToolUse entry that records every step, as the kill and job guards do,
// so it starts no process of its own on the calls it lets through.
const GuardGUI = "gui"

// screenBudget bounds the screen's read so the guard ends inside the
// recording entry's own timeout; past it the screen is unread and the call
// goes through (R9).
const screenBudget = time.Second

// guiHeld runs the GUI guard on a step and reports whether it denied it: a
// hold is recorded and replied, a measure is recorded, and a call the rule
// does not name records nothing.
func guiHeld(in spec.Event, d Deps) bool {
	if in.Tool != ToolBash && !strings.HasPrefix(in.Tool, "mcp__") {
		return false
	}
	v := guiGuard(in, nil, d)
	if !v.deny && !v.held {
		return false
	}
	decision := allow
	switch {
	case v.deny:
		decision = deny
	case v.measured:
		decision = measured
	}
	d.record(in, spec.SpoolGuardDecision, map[string]any{keyGuard: GuardGUI, keyDecision: decision, keyReason: v.reason, keyTool: in.Tool})
	if v.deny {
		_ = d.reply(EvPreToolUse, spec.Reply{Deny: v.reason}) //nolint:errcheck // fails open (R9)
	}
	return v.deny
}

// guiVerdict is the GUI guard's answer, with whether measure mode let
// through a call it would have held.
type guiVerdict struct {
	verdict
	measured bool
}

// guiGuard is the GUI guard: it reads machine.toml's [guards.gui]
// and, only for a call the rule names, the screen, and hands them to
// guard.GUI, which decides. It fails open: whatever it could not read lets
// the call through and is recorded (R9).
func guiGuard(in spec.Event, perr error, d Deps) guiVerdict {
	g := guard.GUIInput{Payload: perr, Tool: in.Tool, Command: in.Command}
	if perr == nil {
		g.Rule, g.RuleErr = guiRule(d)
	}
	if g.RuleErr != nil {
		// Unread, the rule is the defaults: only a call they name is recorded.
		if drives, _ := defaultGUI().Drives(in.Tool, in.Command); !drives {
			return guiVerdict{}
		}
	}
	if g.Rule.On {
		if drives, target := g.Rule.Drives(in.Tool, in.Command); drives && d.Screen != nil {
			ctx, cancel := context.WithTimeout(d.ctx(), screenBudget)
			g.Screen = d.Screen(ctx, target != "")
			cancel()
		} else if drives {
			g.Screen = spec.Screen{Unread: []string{"the screen: no reader"}}
		}
	}
	v := verdictOf(guard.GUI(g))
	return guiVerdict{verdict: v, measured: strings.HasPrefix(v.reason, guard.MeasureWords)}
}

// defaultGUI is the rule machine.toml's defaults make.
func defaultGUI() guard.GUIRule {
	return guard.GUIRule{On: true, Tools: roster.GUITools(), Commands: roster.GUICommands(), Idle: roster.GUIIdle}
}

// guiRule is machine.toml's [guards.gui] as the guard reads it: off when
// the file or the table is not there.
func guiRule(d Deps) (guard.GUIRule, error) {
	p, err := machine.ConfigPath(d.Dirs)
	if err != nil {
		return guard.GUIRule{}, err
	}
	c, err := rostertree.ReadMachine(p)
	if errors.Is(err, machine.ErrNoConfig) {
		return guard.GUIRule{}, nil
	}
	if err != nil {
		return guard.GUIRule{}, err
	}
	g := c.Guards.GUI
	if g == nil {
		return guard.GUIRule{}, nil
	}
	return guard.GUIRule{On: true, Measure: g.Measure(), Tools: g.ToolNames(), Commands: g.CommandPatterns(), Idle: g.IdleDur()}, nil
}
