package cmd

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/jobs"
)

// A round reads which agent holds a job's slot, and when its last one let its slot go,
// and says neither of an agent with no job.
//
// What it costs when this fails: the plan takes a seat that waits for its own gate for an
// idle one, and stands it down.
func TestARoundReadsWhoHoldsAJobsSlot(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	p.session(t, map[string]string{"builder": "idle", "hub": "idle"})
	writeFile(t, machineFile(t), "[jobs.heavy-test]\nslots = 1\ncommands = [\"Bash(go test *)\"]\n")
	d := envDirs(t)
	ended := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	if err := ledger.Append(d, ledger.TakeLine("acme", "hub", ledger.Take{Job: "heavy-test", Command: "go test ./...", Start: ended.Add(-time.Minute), End: ended})); err != nil {
		t.Fatal(err)
	}
	dir, err := jobs.Dir(d, "heavy-test")
	if err != nil {
		t.Fatal(err)
	}
	h, err := jobs.Acquire(t.Context(), jobs.Spec{Dir: dir, Slots: 1, Holder: jobs.Holder{Job: "heavy-test", Project: "acme", Agent: "builder", PID: os.Getpid(), Command: "go test ./..."}})
	if err != nil {
		t.Fatal(err)
	}
	read := func() *crew {
		t.Helper()
		fl, code := openFleet(d, p.file)
		if code != 0 {
			t.Fatalf("the fleet did not open: %d", code)
		}
		fl.read(t.Context())
		return fl
	}
	seen := read().World.Observed
	if o := seen["builder"]; !strings.Contains(o.Job, "holds or waits for a skein job's slot") || !o.JobEnded.IsZero() {
		t.Errorf("builder, which holds the slot: job %q, ended %s", o.Job, o.JobEnded)
	}
	if o := seen["hub"]; o.Job != "" || !o.JobEnded.Equal(ended) {
		t.Errorf("hub, whose job ended at %s: job %q, ended %s", ended, o.Job, o.JobEnded)
	}
	if err := h.Release(); err != nil {
		t.Fatal(err)
	}
	if o := read().World.Observed["builder"]; o.Job != "" {
		t.Errorf("builder, its slot let go: job %q", o.Job)
	}
}
