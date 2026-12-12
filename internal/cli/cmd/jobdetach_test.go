package cmd

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// job wait reads a run that ended from a later call: its exit is the
// command's own, after how it ended and the tail of its log; an id nothing
// was kept for is a usage error; a run still going at --timeout says so and
// exits busy; a run whose process is gone with no exit has no verdict.
//
// What it costs when this fails: a 15-minute gate started from one tool call
// is not read from the next, and runs again.
func TestJobWaitReadsTheVerdictOfADetachedRun(t *testing.T) { //nolint:paralleltest // serial: it sets the wired liveness read
	was := JobRunAlive
	t.Cleanup(func() { JobRunAlive = was })
	JobRunAlive = func(pid int, _ string) spec.Tri {
		if pid == os.Getpid() {
			return spec.Yes
		}
		return spec.No
	}
	d := paths.Dirs{State: isolate.TempDir(t)}
	now := time.Now()
	mk := func(pid int, exit *int) string {
		id, err := jobs.NewDetached(d, now)
		if err != nil {
			t.Fatal(err)
		}
		if err := jobs.WriteDetached(d, jobs.Detached{ID: id, Job: "heavy-test", Command: "make test", PID: pid, Started: now}); err != nil {
			t.Fatal(err)
		}
		if exit != nil {
			if err := jobs.WriteDetachedEnd(d, id, jobs.DetachedEnd{Code: *exit, Ended: now}); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	seven := 7
	id := mk(1<<22, &seven)
	out, code := capture(t, func() int { return JobWait(d, JobWaitOptions{ID: id}) })
	if code != 7 || !strings.Contains(out, "ended with exit 7") {
		t.Errorf("a run that ended: exit %d:\n%s", code, out)
	}
	if _, code := capture(t, func() int { return JobWait(d, JobWaitOptions{ID: "20200101T000000Z-00000000"}) }); code != ending.Code(ending.Usage) {
		t.Errorf("an id nothing was kept for: exit %d", code)
	}
	gone := mk(1<<22, nil)
	if out, code := capture(t, func() int { return JobWait(d, JobWaitOptions{ID: gone}) }); code != 1 || !strings.Contains(out, "no verdict") {
		t.Errorf("a run that died: exit %d:\n%s", code, out)
	}
	running := mk(os.Getpid(), nil)
	if _, code := capture(t, func() int { return JobWait(d, JobWaitOptions{ID: running, Timeout: time.Millisecond}) }); code != ending.Code(ending.Busy) {
		t.Errorf("a run that still runs: exit %d", code)
	}
}
