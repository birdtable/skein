package guard

import (
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Tool is a tool-call guard: its name on the hook line, how it fails, the
// runtime tool it matches, and a probe, its own pure Decide run on a value it
// cannot read. The start checks are not Tools: guard.go's Registry keeps
// those (R4).
type Tool struct {
	// Name is the word after PreToolUse on the hook line.
	Name string
	// Kind is how the guard fails.
	Kind Kind
	// Matches is the runtime tools the guard holds, as the hook's matcher
	// reads them: exact names, joined by |.
	Matches string

	probe func() Decision
}

// NewTool builds a Tool from its pure decide and the unreadable input its
// probe hands it. A Tool with no kind, no tool or no probe cannot be built.
func NewTool[I any](name string, kind Kind, matches string, decide func(I) Decision, unreadable I) Tool {
	if kind != Closed && kind != Open {
		panic(fmt.Sprintf("guard: tool %q has no kind: build it with Closed or Open", name))
	}
	if name == "" || matches == "" || decide == nil {
		panic(fmt.Sprintf("guard: tool %q needs a name, a tool it matches and a decide", name))
	}
	return Tool{Name: name, Kind: kind, Matches: matches, probe: func() Decision { return decide(unreadable) }}
}

// Unreadable is the guard's Decide run on an input it cannot read, or the
// zero Decision and false when the Tool carries no probe.
func (t Tool) Unreadable() (Decision, bool) {
	if t.probe == nil {
		return Decision{}, false
	}
	return t.probe(), true
}

var errUnread = errors.New("unread")

// Tools are the tool-call guards. Ask and Gate are both Closed, each on an
// entry the plugin registers in this order; the rate and GUI guards are Open and runs
// inside the entry that records every step.
var Tools = []Tool{
	NewTool("gate", Closed, ShellTools, Gate, GateInput{Tool: BashTool, Command: "git push", Rule: "git push", Roster: errUnread}),
	NewTool("ask", Closed, AskTool, Ask, AskInput{Tool: AskTool, Roster: errUnread, Words: "unattended"}),
	NewTool("rate", Open, RateTool, Rate, RateInput{To: "shop-lead", Limit: 1, Window: time.Minute, CountErr: errUnread}),
	NewTool("held", Open, HeldTool, Held, HeldInput{Sender: "hub", Receiver: "builder-2", RunsErr: errUnread}),
	NewTool("gui", Open, GUITools, GUI, GUIInput{Tool: BashTool, Command: "xdotool windowactivate 7 && cliclick c:1,1", Rule: GUIRule{On: true, Commands: []string{`\bcliclick\b`}}, Screen: spec.Screen{Unread: []string{"the lock: unread", "the idle time: unread"}}}),
}

// ClosedTools are the Tools that fail closed, by name, with the tool each matches.
func ClosedTools() map[string]string {
	m := map[string]string{}
	for _, t := range Tools {
		if t.Kind == Closed {
			m[t.Name] = t.Matches
		}
	}
	return m
}
