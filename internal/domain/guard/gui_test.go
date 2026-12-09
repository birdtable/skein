package guard

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// plant is a GUI call as an agent sends it: a click by cliclick, under a
// rule that names it and wants a minute away from the keyboard.
func plant(locked bool, idle time.Duration, measure bool) GUIInput {
	return GUIInput{
		Tool: BashTool, Command: "cliclick c:200,300",
		Rule:   GUIRule{On: true, Measure: measure, Commands: []string{`\bcliclick\b`}, Idle: time.Minute},
		Screen: spec.Screen{Locked: &locked, Idle: &idle},
	}
}

// The GUI guard's gate: a plant GUI call is held while the screen is locked, and
// held while the idle reading says a person typed under the rule's minute
// ago; the same call passes when idle and unlocked; measure mode lets the
// held call through and marks it, so its count per agent reads from the
// spool.
//
// What it costs when this fails: an agent types into the operator's
// frontmost app while they work in it, or spends a night driving windows
// a locked screen draws empty (1 Dec, 27 Nov).
func TestTheGUIGuardHoldsAScreenThatIsNotFree(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		in         GUIInput
		deny, held bool
		says       string
	}{
		{"locked", plant(true, time.Hour, false), true, true, "the screen is locked"},
		{"a person typed 5s ago", plant(false, 5*time.Second, false), true, true, "a person used the keyboard or pointer 5s ago, under the 1m0s"},
		{"idle and unlocked", plant(false, 90*time.Second, false), false, true, "the screen is free: unlocked, idle 1m30s"},
		{"measure, locked", plant(true, time.Hour, true), false, true, MeasureWords + "the screen is locked"},
		{"measure, free", plant(false, time.Hour, true), false, true, "the screen is free"},
	} {
		d := GUI(tc.in)
		if d.Deny != tc.deny || d.Held != tc.held || !strings.Contains(d.Reason, tc.says) {
			t.Errorf("%s: %+v, want deny %v held %v saying %q", tc.name, d, tc.deny, tc.held, tc.says)
		}
	}
}

// R9: the GUI guard fails open. A reading it does not have lets the call
// through and says it was unread, never "unlocked" or "idle"; the payload
// or machine.toml unread passes too, recorded. A call the rule does not
// name, or no rule, passes unrecorded.
//
// What it costs when this fails: a Linux box, which has no ioreg, holds
// every click forever, or a locked Mac reads as a free one.
func TestTheGUIGuardLetsThroughWhatItCannotRead(t *testing.T) {
	t.Parallel()
	unread := plant(false, 0, false)
	unread.Screen = spec.Screen{Unread: []string{"the lock: ioreg is not on PATH"}}
	if d := GUI(unread); d.Deny || !d.Held || strings.Contains(d.Reason, "unlocked") || !strings.Contains(d.Reason, "ioreg is not on PATH") {
		t.Errorf("unread screen: %+v", d)
	}
	for name, in := range map[string]GUIInput{
		"payload":      {Payload: errors.New("bad json")},
		"machine.toml": {RuleErr: errors.New("no such file"), Tool: BashTool, Command: "cliclick c:1,1"},
	} {
		if d := GUI(in); d.Deny || !d.Held || d.Reason == "" {
			t.Errorf("%s unread: %+v", name, d)
		}
	}
	other := plant(true, 0, false)
	other.Command = "go test ./..."
	off := plant(true, 0, false)
	off.Rule.On = false
	for name, in := range map[string]GUIInput{"another line": other, "no [guards.gui]": off} {
		if d := GUI(in); d != (Decision{}) {
			t.Errorf("%s: %+v, want an unrecorded pass", name, d)
		}
	}
}

// The rule names the calls: MCP tools by name or prefix, shell lines by
// pattern; keystrokes a line sends to an app it names wait for that app to
// be in front, unless the line brings it there itself.
//
// What it costs when this fails: keystrokes meant for one app land in the
// one a person has in front (1 Dec).
func TestTheGUIGuardKnowsTheCallsAndTheirApp(t *testing.T) {
	t.Parallel()
	r := GUIRule{On: true, Tools: []string{"mcp__computer-use__*", "mcp__shot__take"}, Commands: []string{`\bosascript\b.*\bkeystroke\b`}, Idle: time.Minute}
	for _, tc := range []struct {
		tool, line, target string
		drives             bool
	}{
		{"mcp__computer-use__left_click", "", "", true},
		{"mcp__shot__take", "", "", true},
		{"mcp__shot__list", "", "", false},
		{BashTool, `osascript -e 'tell application "Notes" to keystroke "a"'`, "Notes", true},
		{BashTool, `osascript -e 'tell application "Notes" to activate' -e 'tell application "System Events" to keystroke "a"'`, "", true},
		{BashTool, "osascript -e 'display notification \"x\"'", "", false},
	} {
		if drives, target := r.Drives(tc.tool, tc.line); drives != tc.drives || target != tc.target {
			t.Errorf("%s %q: drives %v target %q", tc.tool, tc.line, drives, target)
		}
	}
	idle, unlocked := time.Hour, false
	in := GUIInput{Tool: BashTool, Command: `osascript -e 'tell application "Notes" to keystroke "a"'`, Rule: r, Screen: spec.Screen{Locked: &unlocked, Idle: &idle, Front: "Mail"}}
	if d := GUI(in); !d.Deny || !strings.Contains(d.Reason, "Mail is in front, not Notes") {
		t.Errorf("another app in front: %+v", d)
	}
	in.Screen.Front = "Notes"
	if d := GUI(in); d.Deny || !strings.Contains(d.Reason, "Notes in front") {
		t.Errorf("its app in front: %+v", d)
	}
}
