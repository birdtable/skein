//go:build cgo

package acceptance

import (
	"maps"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The built skein-hook waits at a running agent's stop on the running
// Engine: it is still there once its first look would have passed, and a
// note sent to the agent ends it with exit 2 and the note's words, which
// skein beside it read and took.
//
// What it costs when this fails: an idle agent's wait ends at once or never
// hears of its note, in the release alone, where the two programs are real.
func TestTheBuiltSmallProgramWaitsAndWakesOnANote(t *testing.T) {
	t.Parallel()
	_, env, run := sendFleet(t, false)
	folder := filepath.Join(env[clitest.VarData], "skein", "tidy", "agents", "builder-1")
	bin := isolate.TempDir(t)
	skeinProgram.Install(t, bin, "skein")
	testkit.Build("cmd/skein-hook").Install(t, bin, "skein-hook")

	vars := map[string]string{"SKEIN_FLEET": "tidy", "SKEIN_AGENT": "builder-1", "SKEIN_ROSTER": rosterOf(t, env, "tidy"), "CLAUDE_PID": ""}
	maps.Copy(vars, env)
	vars[appdirs.HomeVar] = isolate.TempDir(t)
	wait := exec.CommandContext(t.Context(), filepath.Join(bin, "skein-hook"), "hook", "claude", "Stop", "wait") //nolint:gosec // the program this test installed
	wait.Dir, wait.Env = folder, testkit.Clean(nil)
	for k, v := range vars {
		wait.Env = append(wait.Env, k+"="+v)
	}
	wait.Stdin = strings.NewReader(`{"session_id":"0f1e2d3c-4b5a-4968-8776-655443322110","hook_event_name":"Stop"}`)
	var said strings.Builder
	wait.Stderr = &said
	if err := wait.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); _ = wait.Wait() }()
	select {
	case <-done:
		t.Fatalf("the wait ended with nothing to tell: exit %d\n%s", wait.ProcessState.ExitCode(), said.String())
	case <-time.After(4 * time.Second): // past its first look, at 2 s: it holds its read
	}
	posted(t, run("agent", "send", "builder-1", "the review is yours"))
	select {
	case <-done:
	case <-time.After(20 * time.Second): // under a check's 30 s: the Engine's own word woke it
		t.Fatal("20s after its note the agent still waits")
	}
	if code := wait.ProcessState.ExitCode(); code != 2 || !strings.Contains(said.String(), "the review is yours") {
		t.Errorf("the note: exit %d, want 2 and the note's words:\n%s", code, said.String())
	}
}
