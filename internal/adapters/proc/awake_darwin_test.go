//go:build darwin

package proc

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// The hold is a real caffeinate tied to the process it holds for: one per
// process however many times a session starts, and gone once that process
// ends, so a parked or stopped session lets the Mac sleep.
//
// What it costs when this fails: the Mac sleeps under a running session, or
// a hold outlives its session and the Mac never sleeps.
func TestHoldAwakeEndsWithItsProcess(t *testing.T) {
	// This test runs the host's own pgrep and caffeinate, so it needs a host
	// that can list its processes; one that cannot fails it here, by name.
	if _, err := holdLook(gp.Run, []string{"no-such-hold"}); err != nil {
		t.Fatalf("this host cannot list its processes, which this test needs: %v", err)
	}
	session := exec.Command("/bin/sleep", "60")
	if err := session.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Process.Kill() })
	pid := session.Process.Pid
	holds := func() int {
		out, err := exec.CommandContext(t.Context(), pgrepPath, "-x", "-f", strings.Join(awakeArgs(pid), " ")).Output() //nolint:gosec // G204: the test's own args
		var exit *exec.ExitError
		if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
			t.Fatalf("pgrep could not say how many holds there are: %v", err)
		}
		return len(strings.Fields(string(out)))
	}
	if got := HoldAwake(paths.Dirs{}, pid); got != AwakeHeld {
		t.Fatalf("first start: %q", got)
	}
	if got := HoldAwake(paths.Dirs{}, pid); got != AwakeKept {
		t.Fatalf("a second start for the same process: %q", got)
	}
	if n := holds(); n != 1 {
		t.Fatalf("%d holds for one process, want 1", n)
	}
	if err := session.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = session.Wait()
	for deadline := time.Now().Add(5 * time.Second); holds() > 0; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the hold outlived the process it held for")
		}
	}
}

// The Mac's start reads a failed look the same way.
//
// What it costs when this fails: the Mac gathers a second caffeinate each
// time its process list cannot be read.
func TestTheMacStartsNoHoldAfterAFailedLook(t *testing.T) {
	t.Parallel()
	got := holdMac(awakeArgs(4711),
		func([]string) (bool, error) { return false, errors.New("pgrep exited 3") },
		func(a []string) error { t.Errorf("a hold was started: %q", a); return nil })
	if got != unlooked(errors.New("pgrep exited 3")) {
		t.Errorf("the start event says %q", got)
	}
}
