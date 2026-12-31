package guard

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// aimedClick brings a window to the front, then clicks in it.
const aimedClick = "xdotool windowactivate 7 && cliclick c:200,300"

// plant is a GUI call as an agent sends it: a click by cliclick, under a
// rule that names it and wants a minute away from the keyboard.
func plant(locked bool, idle time.Duration, measure bool) GUIInput {
	return GUIInput{
		Tool: BashTool, Command: aimedClick,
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
		{"a person typed 5s ago", plant(false, 5*time.Second, false), true, true, "a person used the keyboard or pointer within the last 1m0s"},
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
// What it costs when this fails: a machine whose lock nothing here reads holds
// every screen tool forever, or a locked Mac reads as a free one.
func TestTheGUIGuardLetsThroughWhatItCannotRead(t *testing.T) {
	t.Parallel()
	unread := plant(false, 0, false)
	unread.Screen = spec.Screen{Unread: []string{"the lock: its program is not on PATH"}}
	if d := GUI(unread); d.Deny || !d.Held || strings.Contains(d.Reason, "unlocked") || !strings.Contains(d.Reason, "its program is not on PATH") {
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

// Every line the default commands read is held on a free screen unless it first
// activates the app its keys or clicks are for, and passes once it does; an
// activate after the click, for another app, only printed, or a Python
// environment's script is none.
//
// What it costs when this fails: keystrokes meant for one app land in the
// one a person has in front (1 Dec).
func TestTheGUIGuardHoldsEveryKeyOrClickLineThatDoesNotFirstActivateItsApp(t *testing.T) {
	t.Parallel()
	idle, unlocked := time.Hour, false
	r := GUIRule{On: true, Commands: roster.GUICommands(), Idle: time.Minute}
	gui := func(line string) Decision {
		return GUI(GUIInput{Tool: BashTool, Command: line, Rule: r, Screen: spec.Screen{Locked: &unlocked, Idle: &idle}})
	}
	for _, line := range guiLines(t, "gui-held.txt") {
		if d := gui(line); !d.Deny || !strings.Contains(d.Reason, "does not first activate the app") || !strings.Contains(d.Reason, "to activate") {
			t.Errorf("%q: %+v, want held for not activating its app first", line, d)
		}
	}
	for _, line := range guiLines(t, "gui-activated.txt") {
		if d := gui(line); d.Deny || !d.Held {
			t.Errorf("%q: %+v, want let through on a free screen", line, d)
		}
	}
	// a program's name that only stands in a line runs nothing
	for _, line := range guiLines(t, "gui-named.txt") {
		if d := gui(line); d.Deny || d.Held {
			t.Errorf("%q: %+v, want passed, since it runs no such program", line, d)
		}
	}
	// a program that reads its script from a heredoc runs what the script says
	fed, err := os.ReadFile(filepath.Join("testdata", "gui-fed.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if d := gui(string(fed)); !d.Deny {
		t.Errorf("%q: %+v, want held", fed, d)
	}
}

// guiLines are a testdata file's shell lines, one each: lines the guard only
// reads.
func guiLines(t *testing.T, name string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(b), "\r", "")), "\n")
	if len(lines) < 3 {
		t.Fatalf("%s holds %d lines", name, len(lines))
	}
	return lines
}

// The rule names the calls: MCP tools by name or prefix, shell lines by
// pattern. An MCP tool is never held for activating no app.
//
// What it costs when this fails: every screen tool is held for good, or a
// line the rule names goes unseen.
func TestTheGUIGuardKnowsTheCalls(t *testing.T) {
	t.Parallel()
	r := GUIRule{On: true, Tools: []string{"mcp__computer-use__*", "mcp__shot__take"}, Commands: []string{`\bcliclick\b`}, Idle: time.Minute}
	for _, tc := range []struct {
		tool, line   string
		drives, bare bool
	}{
		{"mcp__computer-use__left_click", "", true, false},
		{"mcp__shot__take", "", true, false},
		{"mcp__shot__list", "", false, false},
		{BashTool, "cliclick c:1,1", true, true},
		{BashTool, aimedClick, true, false},
		{BashTool, "go test ./...", false, false},
	} {
		if drives, bare := r.Drives(tc.tool, tc.line); drives != tc.drives || bare != tc.bare {
			t.Errorf("%s %q: drives %v bare %v", tc.tool, tc.line, drives, bare)
		}
	}
}
