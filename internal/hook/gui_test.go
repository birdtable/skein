package hook

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// aimedClick brings a window to the front, then clicks in it.
const aimedClick = "xdotool windowactivate 7 && cliclick c:200,300"

// guiFixture is the acme fixture on a machine whose machine.toml says
// toml, its screen read as screen, and the times it was read counted.
func guiFixture(t *testing.T, toml string, screen spec.Screen) (*fixture, *int) {
	t.Helper()
	x := newFixture(t, "builder-2", "building")
	x.d.Dirs.Config = t.TempDir()
	if toml != "" {
		if err := os.WriteFile(filepath.Join(x.d.Dirs.Config, "machine.toml"), []byte(toml), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reads := 0
	x.d.Screen = func(within time.Duration) spec.Screen {
		if reads++; within != time.Minute {
			t.Errorf("the input was asked for within %s, want the rule's minute", within)
		}
		return screen
	}
	return x, &reads
}

// guiDecisions are the GUI guard's records among the step's events.
func guiDecisions(x *fixture) []spec.SpoolEvent {
	var out []spec.SpoolEvent
	for _, e := range x.events {
		if e.Kind == "guard.decision" && e.Str("guard") == GuardGUI {
			out = append(out, e)
		}
	}
	return out
}

// guiReason is whether the step left one GUI record whose reason says want.
func guiReason(x *fixture, want string) bool {
	g := guiDecisions(x)
	return len(g) == 1 && strings.Contains(g[0].Str("reason"), want)
}

// screenOf is a screen read as locked or not, and used by a person or not.
func screenOf(locked, input bool) spec.Screen {
	return spec.Screen{Locked: &locked, Input: &input}
}

// The GUI guard's gate through the hook: the plant GUI call, a click by cliclick, is
// held while the screen is locked and while a person typed within the
// rule's idle, passes when neither is so, and in measure mode passes
// and is recorded as measured, the spool's count per agent. A call the rule
// does not name reads no screen, and a machine with no [guards.gui] holds
// nothing.
//
// What it costs when this fails: guard.GUI decides right and the hook never
// asks it, or asks with a screen it never read, and an agent types into the
// operator's frontmost app.
func TestTheHookHoldsAGUICallWhileTheScreenIsNotFree(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	click := bash(aimedClick)
	const hold = "[guards.gui]\nidle = \"60s\"\n"
	for _, tc := range []struct {
		name, toml, decision string
		screen               spec.Screen
		denied               bool
	}{
		{"locked", hold, deny, screenOf(true, false), true},
		{"a person typed", hold, deny, screenOf(false, true), true},
		{"no input, unlocked", hold, allow, screenOf(false, false), false},
		{"no app activated, no input, unlocked", hold, deny, screenOf(false, false), true},
		{"measure, locked", "[guards.gui]\nmode = \"measure\"\n", measured, screenOf(true, false), false},
	} {
		x, reads := guiFixture(t, tc.toml, tc.screen)
		line := click
		if strings.HasPrefix(tc.name, "no app") {
			line = bash("cliclick c:200,300")
		}
		if code := x.run("PreToolUse", "", line); code != 0 {
			t.Fatalf("%s: exit %d", tc.name, code)
		}
		if got := denied(t, x) != ""; got != tc.denied || *reads != 1 {
			t.Errorf("%s: denied %v, %d screen reads: %s", tc.name, got, *reads, x.out.String())
		}
		if g := guiDecisions(x); len(g) != 1 || g[0].Str("decision") != tc.decision {
			t.Errorf("%s: recorded %+v", tc.name, x.events)
		}
	}
	for name, tc := range map[string]struct{ toml, payload string }{
		"another line":    {hold, bash("go test ./...")},
		"no [guards.gui]": {"[guards]\naccount_reserve = 90\n", click},
		"no machine.toml": {"", click},
	} {
		x, reads := guiFixture(t, tc.toml, screenOf(true, true))
		if x.run("PreToolUse", "", tc.payload); x.out.Len() != 0 || len(guiDecisions(x)) != 0 || *reads != 0 {
			t.Errorf("%s: held, recorded or read the screen: %s %+v %d", name, x.out.String(), x.events, *reads)
		}
	}
}

// R9: the GUI guard fails open. A machine.toml that does not read, a screen
// the OS did not give, a hook with no screen reader and a contract mismatch
// let the call through, since it runs in the entry that only records, and say why where it is recorded; the ask guard,
// closed, still refuses on the mismatch.
//
// What it costs when this fails: a Linux box, where no screen is read, holds every
// click, or a broken machine.toml stops every agent's shell.
func TestTheGUIGuardFailsOpen(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	click := bash(aimedClick)
	x, _ := guiFixture(t, "[guards.gui]\nmode = \"block\"\n", spec.Screen{})
	if x.run("PreToolUse", "", click); denied(t, x) != "" || !guiReason(x, "machine.toml could not be read") {
		t.Errorf("broken machine.toml: %s %+v", x.out.String(), x.events)
	}
	x, _ = guiFixture(t, "[guards.gui]\n", spec.Screen{Unread: []string{"the lock: no console session"}})
	if x.run("PreToolUse", "", click); denied(t, x) != "" || !guiReason(x, "no console session") {
		t.Errorf("unread screen: %s %+v", x.out.String(), x.events)
	}
	x, _ = guiFixture(t, "[guards.gui]\n", spec.Screen{})
	x.d.Screen = nil
	if x.run("PreToolUse", "", click); denied(t, x) != "" || !guiReason(x, "no reader") {
		t.Errorf("no reader: %s %+v", x.out.String(), x.events)
	}
	x, _ = guiFixture(t, "[guards.gui]\n", screenOf(true, true))
	x.d.Env.Contract = "0"
	if code := x.run("PreToolUse", "", click); code != 0 || denied(t, x) != "" {
		t.Errorf("a mismatch refused an open guard's call: %s", x.out.String())
	}
	if x.run("PreToolUse", GuardAsk, ask); denied(t, x) == "" {
		t.Error("a mismatch no longer refuses a closed guard")
	}
}
