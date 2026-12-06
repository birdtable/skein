//go:build unix

package tmux

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// A held job runs the command as argv and returns its own exit status, 128
// + the signal for a killed one. The caller's open file, the slot's lock in
// skein job, is not handed to the command as fd 3 (#3521). An fd 3 the test
// itself inherited (an outer skein job's, or the pre-push hook's pipe) may
// pass through, so the command compares fd 3's inode with the held file's,
// ls -Li, and never reads it: a read of an inherited pipe waits for an EOF
// that never comes. Not test's -ef: macOS gives /dev/fd/3 a device of its
// own. No fd 3 passes.
func TestAHeldJobKeepsItsStatusAndNoDescriptor(t *testing.T) { //nolint:paralleltest // serial: HoldJob forwards the process's own interrupt and terminate, and reads jobLeft, which another test swaps
	ctx := context.Background()
	held, err := os.CreateTemp(t.TempDir(), "slot")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	fi, err := held.Stat()
	if err != nil {
		t.Fatal(err)
	}
	ino := strconv.FormatUint(uint64(fi.Sys().(*syscall.Stat_t).Ino), 10) //nolint:forcetypeassert,unconvert // unix only; Ino's width differs by OS
	if code, err := HoldJob(ctx, io.Discard, []string{"sh", "-c", `[ "$(ls -Li /dev/fd/3 2>/dev/null | awk '{print $1}')" = ` + ino + ` ] && exit 3; exit 0`}); err != nil || code != 0 {
		t.Errorf("the command was handed the caller's file as fd 3: %d %v", code, err)
	}
	if code, err := HoldJob(ctx, io.Discard, []string{"sh", "-c", "kill -9 $$"}); err != nil || code != 137 {
		t.Errorf("killed: %d %v", code, err)
	}
	if code, err := HoldJob(ctx, io.Discard, []string{"no-such-program-skein"}); err == nil || code != 127 {
		t.Errorf("missing: %d %v", code, err)
	}
	if _, err := HoldJob(ctx, io.Discard, nil); err == nil {
		t.Error("nothing ran")
	}
}

// #140: a held job is done only when its whole process group is: a
// terminate goes to the group, and a process that ignores it for a while
// holds the job, and so the slot, until it exits; one the command left
// behind when it exited on its own holds it too.
//
// What it costs when this fails: a killed make verify lets its slot go
// while its test processes still run, and the next heavy run starts on top
// of them.
func TestAHeldJobEndsWhenItsWholeGroupHas(t *testing.T) { //nolint:paralleltest // serial: it sends this process a terminate for HoldJob to forward
	ctx := context.Background()
	ready := filepath.Join(t.TempDir(), "ready")
	stubborn := `sh -c 'trap "" TERM; : > ` + ready + `; sleep 1' & `
	start := time.Now()
	if code, err := HoldJob(ctx, io.Discard, []string{"sh", "-c", stubborn + "sleep 0.3; exit 4"}); err != nil || code != 4 {
		t.Errorf("left behind: %d %v", code, err)
	}
	if d := time.Since(start); d < 900*time.Millisecond {
		t.Errorf("the job ended in %s, before the process it left behind", d)
	}

	start = time.Now()
	_ = os.Remove(ready)
	go func() {
		// terminate once the stubborn process has said it ignores TERM: on a
		// loaded machine a fixed wait can land before its trap is set, and
		// the process dies of the signal
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for end := time.After(10 * time.Second); ; {
			if _, err := os.Stat(ready); err == nil {
				break
			}
			select {
			case <-tick.C:
				continue
			case <-end:
			}
			break
		}
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM) //nolint:forbidigo // the signal itself is what this test sends and reads
	}()
	if code, err := HoldJob(ctx, io.Discard, []string{"sh", "-c", stubborn + "sleep 30"}); err != nil || code != 128+int(syscall.SIGTERM) { //nolint:forbidigo // the signal itself is what this test sends and reads
		t.Errorf("terminated: %d %v", code, err)
	}
	if d := time.Since(start); d < 900*time.Millisecond || d > 10*time.Second {
		t.Errorf("a terminated job ended in %s: before the process that ignored it, or never passed it on", d)
	}
}
