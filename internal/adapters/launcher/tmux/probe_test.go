package tmux

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// #3462: the first start asks the fake tmux how it reports a pane that
// exited 7. One that answers "1 0", as psmux v3.4.0 does, is refused, naming
// the program, its version and what skein needs; the start makes no session
// and the probe leaves none, and the answer is kept, so a second start asks
// nothing. One that answers "1 7" starts.
//
// What it costs when this fails: on a Windows PC every crash of an agent
// reads as a clean end, and nothing restarts it.
func TestTheFirstStartRefusesATmuxThatHidesTheExitCode(t *testing.T) {
	ctx := context.Background()
	dir := fakeTmux(t)
	t.Setenv("SKEIN_FAKE_TMUX_PROBE", "0")
	tm := &Launcher{Run: Exec}
	_, err := tm.Start(ctx, "acme", "hub", spec.Command{Argv: []string{"claude"}})
	if err == nil || !strings.Contains(err.Error(), "not ready") || !strings.Contains(err.Error(), "tmux fake") ||
		!strings.Contains(err.Error(), `"1 0"`) || !strings.Contains(err.Error(), needed) {
		t.Fatalf("a tmux that reports 1 0: %v", err)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "sessions")); len(left) != 0 {
		t.Errorf("sessions left: %v", left)
	}
	before, _ := os.ReadFile(filepath.Join(dir, "probe.log"))
	if _, err := tm.Start(ctx, "acme", "hub", spec.Command{Argv: []string{"claude"}}); err == nil || !strings.Contains(err.Error(), "not ready") {
		t.Errorf("a second start: %v", err)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "probe.log")); len(before) == 0 || string(after) != string(before) {
		t.Errorf("a second start asked tmux again:\n%s", strings.TrimPrefix(string(after), string(before)))
	}

	t.Setenv("SKEIN_FAKE_TMUX_PROBE", "7")
	tm = &Launcher{Run: Exec}
	if _, err := tm.Start(ctx, "acme", "hub", spec.Command{Argv: []string{"claude"}}); err != nil {
		t.Fatalf("a tmux that reports 1 7: %v", err)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "sessions")); len(left) != 1 || left[0].Name() != "acme_hub" {
		t.Errorf("sessions: %v", left)
	}
}

// #3462: the probe pane is one string, "exit 7", sent through
// respawn-pane once remain-on-exit is set, so tmux runs it through its own
// default shell: sh on Unix, and whatever psmux runs on a Windows PC, where
// there is no sh. The answer decides the same way whatever the shell: a pane
// that reports 7 tells the code, one that reports 0 is refused.
//
// What it costs when this fails: on a Windows PC the probe asks psmux to run
// a program it has not got, and skein says it could not ask instead of
// naming the psmux that hides a crash.
func TestTheProbeTellsTheCodeFromARefusalThroughTmuxsOwnShell(t *testing.T) { //nolint:paralleltest // serial: it sets the fake tmux's environment
	ctx := context.Background()
	for _, c := range []struct {
		status string
		ok     bool
	}{{"7", true}, {"0", false}} {
		dir := fakeTmux(t)
		t.Setenv("SKEIN_FAKE_TMUX_PROBE", c.status)
		err := (&Launcher{Run: Exec}).probe(ctx, probeCommand)
		if c.ok && err != nil {
			t.Errorf("a pane that reports %s: %v", c.status, err)
		}
		if !c.ok && (err == nil || !strings.Contains(err.Error(), "not ready") || !strings.Contains(err.Error(), `"1 0"`)) {
			t.Errorf("a pane that reports %s was not refused: %v", c.status, err)
		}
		log, _ := os.ReadFile(filepath.Join(dir, "probe.log"))
		if lines := strings.Split(string(log), "\n"); len(lines) < 3 || strings.Contains(lines[0], "--") ||
			!strings.HasPrefix(lines[1], "set-option ") || !strings.HasSuffix(lines[2], ": exit 7") || !strings.HasPrefix(lines[2], "respawn-pane -k -t ") {
			t.Errorf("the probe sent tmux:\n%s\nwant a bare new-session, remain-on-exit, then respawn-pane into \"exit 7\"", log)
		}
	}
}
