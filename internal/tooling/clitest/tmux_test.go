package clitest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/initfleet"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A run's child never reaches the machine's tmux. The child is the
// built binary, no test, so tmuxexec's own guard (testing.Testing) does not
// reach it: the confinement hands it the launcher's fake, in the case's
// home. Here a tmux first on the child's PATH notes every call, and a plan
// over a roster that init's writer wrote lists its sessions: through the fake, never
// through the PATH's.
//
// What it costs when this fails: an acceptance test's plan reads the
// person's live tmux sessions, and the suite answers differently on a
// machine with a tmux server than on one without.
func TestARunNeverReachesTheMachinesTmux(t *testing.T) {
	t.Parallel()
	onPath := t.TempDir()
	reached := filepath.Join(t.TempDir(), "reached")
	// the PATH's tmux notes the call and answers as tmux with no server does
	script := "#!/bin/sh\necho \"$*\" >> '" + reached + "'\necho 'no server running' >&2\nexit 1\n"
	isolate.WriteProgram(t, filepath.Join(onPath, "tmux"), []byte(script), 0o700)
	env := map[string]string{"PATH": onPath + string(os.PathListSeparator) + os.Getenv("PATH")}
	dir := t.TempDir()
	// by init's own writer: the command starts an Engine too, which this test has no use for
	p, err := initfleet.Make(initfleet.Options{Dir: dir, Project: "acme", Repo: "me/acme", Pin: initfleet.DefaultPin})
	if err == nil {
		err = p.Apply()
	}
	if err != nil {
		t.Fatalf("the roster: %v", err)
	}
	r := RunIn(t, dir, env, "fleet", "start", "-n")
	if b, err := os.ReadFile(reached); err == nil {
		t.Errorf("the child ran the tmux on PATH: %s\nthe plan said:\n%s", b, r.Out())
	}
	calls, err := os.ReadFile(filepath.Join(Home(t), FakeTmuxDir, "calls.log"))
	if err != nil || !strings.Contains(string(calls), "list-sessions") {
		t.Errorf("the fake tmux heard no list-sessions, so the plan asked no tmux: %v\n%s\nthe plan said:\n%s", err, calls, r.Out())
	}
}
