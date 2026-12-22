package superset

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// restarted plays a restart of the machine and is the launcher after it: one
// with the same records and nothing remembered.
func restarted(t *testing.T, s *Launcher) *Launcher {
	t.Helper()
	fakeCall(t, s, "restart")
	return &Launcher{Run: s.Run, Records: s.Records}
}

func fakeCall(t *testing.T, s *Launcher, args ...string) {
	t.Helper()
	if _, err := s.Run(t.Context(), append([]string{"superset", "fake"}, args...)); err != nil {
		t.Fatal(err)
	}
}

// panesOf is the pane of each terminal the desktop shows in ws.
func panesOf(t *testing.T, s *Launcher, ws string) map[string]string {
	t.Helper()
	ps, err := s.panes(t.Context(), ws)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for _, p := range ps {
		m[p.Terminal] = p.ID
	}
	return m
}

// clickAll opens every tab of ws, as a person going through them does.
func clickAll(t *testing.T, s *Launcher, ws string, panes map[string]string) {
	t.Helper()
	for _, p := range panes {
		fakeCall(t, s, "click", "--workspace", ws, "--pane", p)
	}
}

// agents is how many terminals of ws run the agent.
func agents(t *testing.T, dir, ws string) int {
	t.Helper()
	fs, err := filepath.Glob(filepath.Join(dir, "ws", ws, "terms", "*", "command"))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range fs {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "claude ") {
			n++
		}
	}
	return n
}

// throughScript is the launcher's script on a start's line.
var throughScript = regexp.MustCompile(` sh \S*agent\.sh\S* `)

// bound is s as an older skein was: Superset's hook knows its agents.
func bound(s *Launcher) *Launcher {
	run := s.Run
	return &Launcher{Records: s.Records, Run: func(ctx context.Context, argv []string) ([]byte, error) {
		argv = slices.Clone(argv)
		for i := range argv {
			argv[i] = throughScript.ReplaceAllString(argv[i], " ")
		}
		return run(ctx, argv)
	}}
}

// After a restart Superset brings an agent back when a person opens its old
// tab. One a start of this skein made is never brought back, before the next
// start or after it. One an older skein made is not after the next start: its
// tab is closed with its terminal, or put away where Superset does not list it.
//
// What it costs when this fails: a click on an old tab runs a second copy of
// an agent, in the same folder and the same conversation.
func TestAnOldTabStartsNoSecondCopy(t *testing.T) {
	for name, c := range map[string]struct {
		older, early bool
		ended        string
	}{
		"clicked before the start":        {early: true},
		"clicked after the start":         {},
		"an older skein's, listed, ended": {older: true, ended: "1"},
		"an older skein's, not listed":    {older: true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := fakeSuperset(t)
			t.Setenv("SKEIN_FAKE_SUPERSET_ENDED", c.ended)
			s := &Launcher{Run: Exec, Records: isolate.TempDir(t)}
			first := s
			if c.older {
				first = bound(s)
			}
			h, err := first.Start(t.Context(), "acme", "builder-2", cmd)
			if err != nil {
				t.Fatal(err)
			}
			tabs := panesOf(t, s, h.Key)
			s = restarted(t, s)
			if c.early {
				clickAll(t, s, h.Key, tabs)
				if n := agents(t, dir, h.Key); n != 0 {
					t.Fatalf("a click before the start ran %d agents, want none", n)
				}
			}
			if _, err := s.Start(t.Context(), "acme", "builder-2", cmd); err != nil {
				t.Fatal(err)
			}
			if c.older {
				if now := panesOf(t, s, h.Key); len(now) != 1 {
					t.Errorf("tabs after the start: %v, want the new one alone", now)
				}
			}
			clickAll(t, s, h.Key, tabs)
			if n := agents(t, dir, h.Key); n != 1 {
				t.Errorf("%d agents after a click on every old tab, want 1:\n%s", n, calledSuperset(t, dir))
			}
		})
	}
}

// opened is a launcher after a restart, with a shell a person opened in the
// agent's old tab, and that terminal.
func opened(t *testing.T) (s *Launcher, h spec.Handle, old string) {
	t.Helper()
	s = &Launcher{Run: Exec, Records: isolate.TempDir(t)}
	h, err := s.Start(t.Context(), "acme", "builder-2", cmd)
	if err != nil {
		t.Fatal(err)
	}
	old, _ = s.terminal(h)
	tabs := panesOf(t, s, h.Key)
	s = restarted(t, s)
	if hold, _, err := s.State(t.Context(), h); err != nil || hold.Is != spec.HoldGone {
		t.Fatalf("the agent after the restart: %+v, %v; want gone", hold, err)
	}
	clickAll(t, s, h.Key, tabs)
	return s, h, old
}

// A shell in the old tab that Superset leaves out of its list is left too:
// by the close a round makes of a dead agent before it starts it again, and
// by the start, which puts its tab away and says how to open it again.
//
// What it costs when this fails: skein ends what a person runs there.
func TestAShellSupersetDoesNotListIsLeft(t *testing.T) {
	dir := fakeSuperset(t)
	s, h, old := opened(t)
	t.Setenv("SKEIN_FAKE_SUPERSET_UNLISTED", "1")
	if err := s.Close(t.Context(), h, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Start(t.Context(), "acme", "builder-2", cmd); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ws", h.Key, "terms", old)); err != nil {
		t.Errorf("the shell is gone: %v\n%s", err, calledSuperset(t, dir))
	}
	left := s.Left("acme", "builder-2")
	if again := "superset panes new-tab --workspace " + h.Key + " --terminal " + old; len(left) != 1 || !strings.Contains(left[0], again) {
		t.Errorf("left %q, want it to say %q", left, again)
	}
	if tab := panesOf(t, s, h.Key)[old]; tab != "" {
		t.Errorf("the old tab %s is still there beside the agent's", tab)
	}
}

// The close a round makes of a dead agent leaves a shell Superset lists as
// running under the agent's old id.
func TestACloseOfADeadAgentLeavesTheShellInItsTab(t *testing.T) { //nolint:paralleltest // serial: it sets the fake's folder in the environment
	fakeSuperset(t)
	s, h, old := opened(t)
	if err := s.Close(t.Context(), h, 0); err != nil {
		t.Fatal(err)
	}
	if live, err := s.running(t.Context(), h.Key); err != nil || !live[old] {
		t.Errorf("the shell was closed: %v, %v", live, err)
	}
}

// A stop still ends an agent that runs in a terminal Superset once left out,
// where skein's own reading says so, and says when it can't read it.
func TestACloseEndsAnAgentSupersetLeftOut(t *testing.T) { //nolint:paralleltest // serial: it sets the fake's folder in the environment
	for name, c := range map[string]struct { //nolint:paralleltest // serial: each sets the fake's folder in the environment
		runs   bool
		unread string
		closed bool
		fails  bool
	}{
		"it runs": {runs: true, closed: true},
		"unread":  {unread: "claude's list", fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			fakeSuperset(t)
			s := &Launcher{Run: Exec, Records: isolate.TempDir(t)}
			s.Alive = func(context.Context, string, string) (bool, string) { return c.runs, c.unread }
			h, err := s.Start(t.Context(), "acme", "builder-2", cmd)
			if err != nil {
				t.Fatal(err)
			}
			term, _ := s.terminal(h)
			st, err := s.handleState(h)
			if err != nil {
				t.Fatal(err)
			}
			s.keepEnd(st, h, term, nil)
			if err := s.Close(t.Context(), h, 0); (err != nil) != c.fails {
				t.Errorf("Close: %v, want an error: %v", err, c.fails)
			}
			if live, err := s.running(t.Context(), h.Key); err != nil || live[term] == c.closed {
				t.Errorf("running after the close: %v, %v; want it closed: %v", live, err, c.closed)
			}
		})
	}
}

// A shell opened between the list and the close is left: Superset is asked
// again right before each close.
func TestAShellOpenedJustBeforeTheCloseIsLeft(t *testing.T) {
	fakeSuperset(t)
	t.Setenv("SKEIN_FAKE_SUPERSET_ENDED", "1")
	s := &Launcher{Run: Exec, Records: isolate.TempDir(t)}
	h, err := s.Start(t.Context(), "acme", "builder-2", cmd)
	if err != nil {
		t.Fatal(err)
	}
	old, _ := s.terminal(h)
	tabs := panesOf(t, s, h.Key)
	s = restarted(t, s)
	run, lists := s.Run, 0
	s.Run = func(ctx context.Context, argv []string) ([]byte, error) {
		out, err := run(ctx, argv)
		if len(argv) > 2 && argv[1] == "terminals" && argv[2] == "list" {
			if lists++; lists == 1 {
				for _, p := range tabs {
					if _, err := run(ctx, []string{"superset", "fake", "click", "--workspace", h.Key, "--pane", p}); err != nil {
						t.Error(err)
					}
				}
			}
		}
		return out, err
	}
	if _, err := s.Start(t.Context(), "acme", "builder-2", cmd); err != nil {
		t.Fatal(err)
	}
	if live, err := s.running(t.Context(), h.Key); err != nil || !live[old] {
		t.Errorf("the shell was closed: %v, %v", live, err)
	}
	if left := s.Left("acme", "builder-2"); len(left) != 1 || !strings.Contains(left[0], old) {
		t.Errorf("left %q, want %s named", left, old)
	}
}

// A shell someone opened in the agent's old tab is theirs: it is left, the
// agent starts beside it, and the launcher names it, at each start until it
// is gone.
//
// What it costs when this fails: skein ends what a person runs there.
func TestAShellInTheOldTabIsLeftAndNamed(t *testing.T) { //nolint:paralleltest // serial: it sets the fake's folder in the environment
	fakeSuperset(t)
	s := &Launcher{Run: Exec, Records: isolate.TempDir(t)}
	h, err := s.Start(t.Context(), "acme", "builder-2", cmd)
	if err != nil {
		t.Fatal(err)
	}
	old, _ := s.terminal(h)
	tabs := panesOf(t, s, h.Key)
	s = restarted(t, s)
	clickAll(t, s, h.Key, tabs)
	for round := range 2 {
		h, err = s.Start(t.Context(), "acme", "builder-2", cmd)
		if err != nil {
			t.Fatal(err)
		}
		live, err := s.running(t.Context(), h.Key)
		if err != nil || !live[old] {
			t.Fatalf("start %d closed the shell: %v, %v", round, live, err)
		}
		if left := s.Left("acme", "builder-2"); len(left) != 1 || !strings.Contains(left[0], old) {
			t.Errorf("start %d left %q, want %s named", round, left, old)
		}
		if err := s.Close(t.Context(), h, 0); err != nil {
			t.Fatal(err)
		}
	}
	// the person closes the tab
	if _, err := s.Run(t.Context(), []string{"superset", "panes", "close", "--workspace", h.Key, "--pane", panesOf(t, s, h.Key)[old]}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Start(t.Context(), "acme", "builder-2", cmd); err != nil {
		t.Fatal(err)
	}
	if left := s.Left("acme", "builder-2"); len(left) != 0 {
		t.Errorf("left %q after its tab was closed, want none", left)
	}
}

// A tab of a person's in the agent's workspace outlives a start after a
// restart, for its own agent to come back in.
//
// What it costs when this fails: a start throws a person's session away.
func TestAPersonsTabInTheWorkspaceStays(t *testing.T) {
	fakeSuperset(t)
	t.Setenv("SKEIN_FAKE_SUPERSET_ENDED", "1")
	s := &Launcher{Run: Exec, Records: isolate.TempDir(t)}
	h, err := s.Start(t.Context(), "acme", "builder-2", cmd)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Run(t.Context(), []string{"superset", "terminals", "create", "--local", "--workspace", h.Key, "--command", "claude --continue", "--json"}); err != nil {
		t.Fatal(err)
	}
	ours, _ := s.terminal(h)
	var theirs string
	for term := range panesOf(t, s, h.Key) {
		if term != ours {
			theirs = term
		}
	}
	s = restarted(t, s)
	if _, err := s.Start(t.Context(), "acme", "builder-2", cmd); err != nil {
		t.Fatal(err)
	}
	if tabs := panesOf(t, s, h.Key); theirs == "" || tabs[theirs] == "" || tabs[ours] != "" {
		t.Errorf("tabs %v; want a person's %s kept and skein's old %s gone", tabs, theirs, ours)
	}
}

// An old terminal Superset can't list, or won't close, is left and named, and
// the agent starts. One skein closed itself is not named.
func TestAnOldTerminalThatCantBeClosedIsNamed(t *testing.T) {
	for name, c := range map[string]struct {
		fail    string
		stopped bool
		// unlisted is an old terminal Superset leaves out of its list
		unlisted bool
		want     int
	}{
		"the list fails":          {fail: "terminals list", want: 1},
		"the close fails":         {fail: "terminals close", want: 1},
		"the desktop is shut":     {fail: "panes", unlisted: true, want: 1},
		"the list, after a stop":  {fail: "terminals list", stopped: true},
		"it is shut after a stop": {fail: "panes", stopped: true},
	} {
		t.Run(name, func(t *testing.T) {
			fakeSuperset(t)
			if !c.unlisted {
				t.Setenv("SKEIN_FAKE_SUPERSET_ENDED", "1")
			}
			s := &Launcher{Run: Exec, Records: isolate.TempDir(t)}
			h, err := s.Start(t.Context(), "acme", "builder-2", cmd)
			if err != nil {
				t.Fatal(err)
			}
			if c.stopped {
				if err := s.Close(t.Context(), h, 0); err != nil {
					t.Fatal(err)
				}
			} else {
				s = restarted(t, s)
			}
			t.Setenv("SKEIN_FAKE_SUPERSET_FAIL", c.fail)
			if _, err := s.Start(t.Context(), "acme", "builder-2", cmd); err != nil {
				t.Fatal(err)
			}
			if left := s.Left("acme", "builder-2"); len(left) != c.want {
				t.Errorf("left %q, want %d", left, c.want)
			}
		})
	}
}

var _ spec.Leaver = (*Launcher)(nil)
