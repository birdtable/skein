package superset

import (
	"context"
	"os"
	"path/filepath"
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

// bound is s as an older skein was: Superset's hook knows its agents.
func bound(s *Launcher) *Launcher {
	run := s.Run
	return &Launcher{Records: s.Records, Run: func(ctx context.Context, argv []string) ([]byte, error) {
		argv = slices.Clone(argv)
		for i := range argv {
			argv[i] = strings.ReplaceAll(argv[i], "-u SUPERSET_TERMINAL_ID ", "")
		}
		return run(ctx, argv)
	}}
}

// After a restart Superset brings an agent back when a person opens its old
// tab. One a start of this skein made is never brought back, before the next
// start or after it. One an older skein made is not after the next start,
// whether or not the desktop's panes can be read.
//
// What it costs when this fails: a click on an old tab runs a second copy of
// an agent, in the same folder and the same conversation.
func TestAnOldTabStartsNoSecondCopy(t *testing.T) {
	for name, c := range map[string]struct {
		older, early bool
		fail         string
	}{
		"clicked before the start":              {early: true},
		"clicked after the start":               {},
		"an older skein's agent":                {older: true},
		"an older skein's, the desktop is shut": {older: true, fail: "panes"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := fakeSuperset(t)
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
			t.Setenv("SKEIN_FAKE_SUPERSET_FAIL", c.fail)
			if _, err := s.Start(t.Context(), "acme", "builder-2", cmd); err != nil {
				t.Fatal(err)
			}
			clickAll(t, s, h.Key, tabs)
			if n := agents(t, dir, h.Key); n != 1 {
				t.Errorf("%d agents after a click on every old tab, want 1:\n%s", n, calledSuperset(t, dir))
			}
		})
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
	if _, err := s.Run(t.Context(), []string{"superset", "terminals", "close", "--local", "--workspace", h.Key, "--terminal", old}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Start(t.Context(), "acme", "builder-2", cmd); err != nil {
		t.Fatal(err)
	}
	if left := s.Left("acme", "builder-2"); len(left) != 0 {
		t.Errorf("left %q after the shell ended, want none", left)
	}
}

// A tab of a person's in the agent's workspace outlives a start after a
// restart, for its own agent to come back in.
//
// What it costs when this fails: a start throws a person's session away.
func TestAPersonsTabInTheWorkspaceStays(t *testing.T) { //nolint:paralleltest // serial: it sets the fake's folder in the environment
	fakeSuperset(t)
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

// What Superset can't say of the old terminal, or a close it refuses, ends
// the start: a click there could still run a second copy.
func TestAnOldTerminalThatCantBeClosedRefusesTheStart(t *testing.T) {
	for _, fail := range []string{"terminals list", "terminals close"} {
		t.Run(fail, func(t *testing.T) {
			dir := fakeSuperset(t)
			s := &Launcher{Run: Exec, Records: isolate.TempDir(t)}
			if _, err := s.Start(t.Context(), "acme", "builder-2", cmd); err != nil {
				t.Fatal(err)
			}
			s = restarted(t, s)
			t.Setenv("SKEIN_FAKE_SUPERSET_FAIL", fail)
			_, err := s.Start(t.Context(), "acme", "builder-2", cmd)
			if err == nil || !strings.Contains(err.Error(), "10000000-") {
				t.Errorf("Start: %v; want a refusal that names the terminal", err)
			}
			if n := strings.Count(calledSuperset(t, dir), "terminals create"); n != 1 {
				t.Errorf("%d creates, want the first alone", n)
			}
		})
	}
}

var _ spec.Leaver = (*Launcher)(nil)
