package orca

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// restartOrca plays a restart of the machine on the stand-in.
func restartOrca(ctx context.Context, l *Launcher) error {
	return l.ask(ctx, &struct{}{}, "fake", "restart")
}

// tabsIn is the folder of every tab the stand-in shows.
func tabsIn(t *testing.T, dir string) []string {
	t.Helper()
	ts, err := filepath.Glob(filepath.Join(dir, "term", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

// restarted is an agent started once, and the machine restarted under it.
func restarted(t *testing.T) (*Launcher, string) {
	t.Helper()
	dir := fakeOrca(t)
	l := launcher(t, dir)
	if _, err := l.Start(t.Context(), "acme", "builder-2", command()); err != nil {
		t.Fatal(err)
	}
	if err := restartOrca(t.Context(), l); err != nil {
		t.Fatal(err)
	}
	return l, dir
}

// An old tab in use is a person's by then: it is left as it is and named, and
// the agent starts beside it. Only one that may hold the agent itself ends
// the start.
//
// What it costs when this fails: skein ends what a person runs in that tab,
// locks an agent out for it, or starts a second copy of the agent.
func TestAnOldTabInUseIsLeft(t *testing.T) {
	node, claude, wsl := proc.LocalFileName("node"), proc.LocalFileName("claude"), proc.LocalFileName("wsl")
	inWSL, asWSL := wsl, ""
	if !elsewhere(wsl) { // a program like any other on this system
		inWSL, asWSL = "", wsl
	}
	for name, c := range map[string]struct {
		procs   held
		mark    string // a file in the terminal's folder
		fail    string
		left    string // the start goes on, and names the tab with this
		refused string // the start ends, with this
	}{
		"a program in it":         {procs: held{child: node}, left: node},
		"a loop in the shell":     {mark: "typed", left: "used"},
		"no time it last printed": {mark: "unclocked", left: "unread"},
		"a program for the shell": {procs: held{shell: "vim"}, left: "vim"},
		"the agent's program":     {procs: held{child: claude}, refused: claude},
		"the agent for the shell": {procs: held{shell: "claude"}, refused: "claude"},
		"a Linux nobody looks in": {procs: held{child: wsl}, refused: inWSL, left: asWSL},
		"a Linux for the shell":   {procs: held{shell: wsl}, refused: inWSL, left: asWSL},
		"no pid read":             {fail: "diagnostics", refused: "unread"},
	} {
		t.Run(name, func(t *testing.T) {
			l, dir := restarted(t)
			c.procs.dir = dir
			l.Procs = func() (spec.Processes, error) { return c.procs, nil }
			t.Setenv("SKEIN_FAKE_ORCA_FAIL", c.fail)
			if c.mark != "" {
				if err := os.WriteFile(filepath.Join(tabsIn(t, dir)[0], c.mark), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, err := l.Start(t.Context(), "acme", "builder-2", command())
			said, creates := strings.Join(l.Left("acme", "builder-2"), "; "), 2
			if c.refused != "" {
				creates = 1
				if err == nil {
					t.Fatal("the start went on beside what may be the agent")
				}
				said = err.Error()
			} else if err != nil {
				t.Fatal(err)
			}
			if want := c.left + c.refused; !strings.Contains(said, want) || !strings.Contains(said, "term_") {
				t.Errorf("said %q; want %q and the terminal", said, want)
			}
			if n, m := calls(t, dir, "terminal close"), calls(t, dir, "terminal create"); n != 0 || m != creates {
				t.Errorf("%d closes, %d creates; want 0 and %d", n, m, creates)
			}
		})
	}
}

// Every shell a person may have chosen is one, those skein writes no line for
// among them, and a program is none.
//
// What it costs when this fails: the empty tab a restart brought back is left
// open at every start, or one with a program in it is closed.
func TestAShellWaitsForALine(t *testing.T) {
	t.Parallel()
	for _, n := range []string{"bash", "sh", "zsh", "dash", "ksh", "fish", "nu"} {
		if !waits(n) {
			t.Errorf("%s is no shell", n)
		}
	}
	for _, n := range []string{"node", "claude", "vim", ""} {
		if waits(n) {
			t.Errorf("%q is a shell", n)
		}
	}
}

// A start that closed the old tab has nothing to name.
func TestAClosedTabIsNotNamed(t *testing.T) { //nolint:paralleltest // serial: it sets the fake's folder in the environment
	l, dir := restarted(t)
	if _, err := l.Start(t.Context(), "acme", "builder-2", command()); err != nil {
		t.Fatal(err)
	}
	if left := l.Left("acme", "builder-2"); len(left) != 0 || len(tabsIn(t, dir)) != 1 {
		t.Errorf("left %q with %d tabs; want none and 1", left, len(tabsIn(t, dir)))
	}
}

// Orca on a Linux server brings a tab back with no shell: list says it exited,
// and nothing names a process for it. The start closes it and goes on.
//
// What it costs when this fails: after a restart of the machine no agent
// starts until a person closes its tab.
func TestATabBackWithNoShellIsClosed(t *testing.T) {
	t.Setenv("SKEIN_FAKE_ORCA_BARE", "exited")
	l, dir := restarted(t)
	if _, err := l.Start(t.Context(), "acme", "builder-2", command()); err != nil {
		t.Fatal(err)
	}
	if n, left := calls(t, dir, "terminal close"), l.Left("acme", "builder-2"); n != 1 || len(left) != 0 || len(tabsIn(t, dir)) != 1 {
		t.Errorf("%d closes, left %q, %d tabs; want 1, none and 1", n, left, len(tabsIn(t, dir)))
	}
}

// A tab with no process that Orca does not call exited may still run: the
// start ends, and the tab is left open.
//
// What it costs when this fails: skein closes a live terminal, which is a kill.
func TestATabWithNoProcessNotSaidExitedIsLeft(t *testing.T) {
	t.Setenv("SKEIN_FAKE_ORCA_BARE", "unverifiable")
	l, dir := restarted(t)
	_, err := l.Start(t.Context(), "acme", "builder-2", command())
	if err == nil || !strings.Contains(err.Error(), "unread") {
		t.Errorf("Start: %v, want it refused as unread", err)
	}
	if n := calls(t, dir, "terminal close"); n != 0 {
		t.Errorf("terminal close ran %d times, want 0", n)
	}
}

// A tab nobody opened since the restart is not in Orca's list and can't be
// closed: the start goes on, and the next one closes it once it was opened.
func TestATabNobodyOpenedIsClosedLater(t *testing.T) { //nolint:paralleltest // serial: it sets the fake's folder in the environment
	l, dir := restarted(t)
	unopened := filepath.Join(tabsIn(t, dir)[0], "unopened")
	if err := os.WriteFile(unopened, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := l.Start(t.Context(), "acme", "builder-2", command())
	if err != nil {
		t.Fatal(err)
	}
	if n := len(tabsIn(t, dir)); n != 2 {
		t.Fatalf("%d tabs, want the old one and the new", n)
	}
	if err := os.Remove(unopened); err != nil {
		t.Fatal(err)
	}
	if err := l.CloseSettled(t.Context(), h, 0, settled()); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Start(t.Context(), "acme", "builder-2", command()); err != nil {
		t.Fatal(err)
	}
	if n := len(tabsIn(t, dir)); n != 1 {
		t.Errorf("%d tabs after the next start, want 1", n)
	}
}

// A person's tab in the agent's folder, under its title, outlives a start
// after a restart: it has another tab id and leaf than skein recorded.
func TestAPersonsTabOutlivesTheRestart(t *testing.T) { //nolint:paralleltest // serial: it sets the fake's folder in the environment
	dir := fakeOrca(t)
	l := launcher(t, dir)
	if _, err := l.Start(t.Context(), "acme", "builder-2", command()); err != nil {
		t.Fatal(err)
	}
	theirs := filepath.Join(dir, "term", plant(t.Context(), t, spec.SessionName("acme", "builder-2")), orcaTabFile)
	tab, err := os.ReadFile(theirs)
	if err != nil {
		t.Fatal(err)
	}
	if err := restartOrca(t.Context(), l); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Start(t.Context(), "acme", "builder-2", command()); err != nil {
		t.Fatal(err)
	}
	kept := false
	for _, d := range tabsIn(t, dir) {
		b, err := os.ReadFile(filepath.Join(d, orcaTabFile))
		kept = kept || err == nil && string(b) == string(tab)
	}
	if n := len(tabsIn(t, dir)); !kept || n != 2 {
		t.Errorf("a person's tab kept: %v, %d tabs; want it and the agent's one", kept, n)
	}
}

const orcaTabFile = "tab"
