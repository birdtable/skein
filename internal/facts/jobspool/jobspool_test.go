package jobspool

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A run put is pending until it is forgotten, a file that is no run goes,
// and a folder the state does not name keeps nothing.
//
// What it costs when this fails: a run the Engine missed is lost, or sent
// again for ever, or a stray file stops the spool.
func TestAPutRunIsPendingUntilItIsForgotten(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	at := time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)
	r := spec.JobRun{Machine: "box", Job: "tests", Slot: 1, StartedAt: at, QueuedAt: at}
	Put(d, r)
	if err := os.WriteFile(filepath.Join(folder(d), "stray.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := Pending(d, 5)
	if len(got) != 1 || got[0].Run.Job != "tests" {
		t.Fatalf("pending %+v, want the one run", got)
	}
	if _, err := os.Stat(filepath.Join(folder(d), "stray.json")); err == nil {
		t.Error("a file that is no run stayed")
	}
	Forget(got[0])
	if left := Pending(d, 5); len(left) != 0 {
		t.Errorf("a forgotten run is still pending: %+v", left)
	}
	Put(paths.Dirs{}, r)
	Drop(paths.Dirs{}, r)
	if Pending(paths.Dirs{}, 5) != nil {
		t.Error("a state folder no one named kept a run")
	}
}
