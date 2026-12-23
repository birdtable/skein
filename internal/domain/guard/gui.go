package guard

// The GUI guard's decision: a call that drives the machine's screen
// is held while the screen is locked or a person used the keyboard or pointer
// in the last Idle, and a shell line that sends keystrokes or clicks without
// activating an app is held whatever the screen says, so no line types into
// whatever a person has in front. It reads nothing: the hook reads
// machine.toml's [guards.gui] and the screen and hands them in. It fails open
// (R9): a reading it does not have does not hold the call, and the decision
// says what was unread, never that the screen was free.

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// GUITools are the runtime tools the GUI guard sees: a shell line, and every
// MCP tool, which [guards.gui] tools narrow to the ones that drive a screen.
const GUITools = BashTool + "|mcp__.*"

// MeasureWords open the reason of a call measure mode let through that it
// would have held, so its count per agent reads from the spool.
const MeasureWords = "measure only, would hold: "

// A GUIRule is [guards.gui] as the guard reads it.
type GUIRule struct {
	// On is a machine whose machine.toml has [guards.gui].
	On bool
	// Measure lets every call through, and records the ones it would hold.
	Measure bool
	// Tools are the MCP tools that drive a screen: a name, or a prefix
	// ending in *.
	Tools []string
	// Commands are regular expressions: a shell line matching one sends
	// keystrokes or clicks.
	Commands []string
	// Idle is how long a person must have left the keyboard and pointer.
	Idle time.Duration
}

// A GUIInput is what the GUI guard decides on.
type GUIInput struct {
	// Payload is why the hook's payload could not be read, nil when it was.
	Payload error
	// Tool and Command are the call: its tool, and a shell tool's line.
	Tool, Command string
	// Rule is machine.toml's rule, and RuleErr why it could not be read.
	Rule    GUIRule
	RuleErr error
	Screen  spec.Screen
}

// activates is a line that brings an app to the front itself, as AppleScript
// says it. A path ending in activate, a Python environment's, is not one.
var activates = regexp.MustCompile(`(^|[^-./\\\w])activate\b`)

// Drives is whether r holds tool, with a shell tool's command: an MCP tool
// its Tools name, or a shell line one of its Commands matches; bare is such a
// line that activates no app. A Commands entry that does not compile matches
// nothing: machine.toml's check refuses one before the guard reads it.
func (r GUIRule) Drives(tool, command string) (drives, bare bool) {
	if tool != BashTool {
		for _, t := range r.Tools {
			if p, ok := strings.CutSuffix(t, "*"); (ok && strings.HasPrefix(tool, p)) || tool == t {
				return true, false
			}
		}
		return false, false
	}
	for _, c := range r.Commands {
		if re, err := regexp.Compile(c); err == nil && re.MatchString(command) {
			return true, !activates.MatchString(command)
		}
	}
	return false, false
}

// GUI is the GUI guard's decision on in: a call it does not hold passes
// unrecorded; one it holds is denied with every reason it is held, or, in
// measure mode, let through with them; one it would let through passes,
// recorded with what it read and what it could not.
func GUI(in GUIInput) Decision {
	switch {
	case in.Payload != nil:
		return Decision{Held: true, Reason: "the hook's payload could not be read, so the call passed: " + in.Payload.Error()}
	case in.RuleErr != nil:
		return Decision{Held: true, Reason: "machine.toml could not be read, so the call passed: " + in.RuleErr.Error()}
	case !in.Rule.On:
		return Decision{}
	}
	drives, bare := in.Rule.Drives(in.Tool, in.Command)
	if !drives {
		return Decision{}
	}
	s := in.Screen
	var holds, read []string
	switch {
	case s.Locked == nil:
	case *s.Locked:
		holds = append(holds, "the screen is locked")
	default:
		read = append(read, "unlocked")
	}
	if s.Idle != nil {
		if *s.Idle < in.Rule.Idle {
			holds = append(holds, fmt.Sprintf("a person used the keyboard or pointer within the last %s", in.Rule.Idle))
		} else {
			read = append(read, "idle "+s.Idle.Round(time.Second).String())
		}
	}
	advice := "Try again when the screen is free."
	if bare {
		advice = "Bring the app it is for to the front in the same line (osascript -e 'tell application \"NAME\" to activate')."
		if len(holds) > 0 {
			advice += " Then try again when the screen is free."
		}
		holds = append(holds, "the line sends keystrokes or clicks and activates no app, so they would go to whatever is in front")
	}
	unread := ""
	if len(s.Unread) > 0 {
		unread = "; unread, so not held on: " + strings.Join(s.Unread, "; ")
	}
	switch {
	case len(holds) == 0:
		return Decision{Held: true, Reason: "the screen is free: " + strings.Join(read, ", ") + unread}
	case in.Rule.Measure:
		return Decision{Held: true, Reason: MeasureWords + strings.Join(holds, "; ") + unread}
	}
	return Decision{Deny: true, Held: true, Reason: "skein holds this call, which drives the screen: " + strings.Join(holds, "; ") + unread + ". " + advice}
}
