package statusread

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/beside"
	"github.com/birdtable/skein/internal/app/capture"
	"github.com/birdtable/skein/internal/facts/derived"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// status --json carries how far the fleet's history is taken in, as the
// worker's last pass kept it in skein's cache: none kept yet is none and
// nothing unread, and one that can't be read is unread, never none (R5).
//
// What it costs when this fails: a machine taking in a long history shows
// no progress anywhere, or one whose progress can't be read shows none
// taken.
func TestStatusCarriesTheIntakesProgress(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Cache: isolate.TempDir(t)}
	if w, unread := WorkerOf(d, "acme", nil); w.Intake != nil || len(unread) > 1 {
		t.Errorf("with none kept: %+v, unread %q; want none", w.Intake, unread)
	}
	want := capture.Progress{Taken: 40, Of: 100, TakenBytes: 4 << 20, OfBytes: 10 << 20, Waiting: 3, Longest: 2 * time.Second, At: time.Unix(1_800_000_000, 0).UTC()}
	if err := derived.Keep(d, "acme", capture.ProgressName, want); err != nil {
		t.Fatal(err)
	}
	if w, _ := WorkerOf(d, "acme", nil); w.Intake == nil || *w.Intake != want {
		t.Errorf("kept: %+v; want %+v", w.Intake, want)
	}
	if err := os.WriteFile(filepath.Join(d.Cache, "acme", capture.ProgressName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	w, unread := WorkerOf(d, "acme", nil)
	if w.Intake != nil || !strings.Contains(strings.Join(unread, "\n"), "the intake's progress") {
		t.Errorf("torn: %+v, unread %q; want none and the progress unread", w.Intake, unread)
	}
}

// status says a prune its fleet's worker runs beside its rounds, and since
// when, from what the worker kept, and says nothing of one that ended.
//
// What it costs when this fails: a prune walks for minutes with no word
// anywhere, as on 14 Dec, when no line said one ran until the watchdog
// ended the worker.
func TestStatusSaysThePruneThatRuns(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Cache: isolate.TempDir(t)}
	at := time.Date(2026, 12, 14, 12, 1, 0, 0, time.UTC)
	stop := make(chan struct{})
	r := beside.New(t.Context(), d, "acme", func() time.Time { return at }, nil)
	r.Start(context.Background(), "prune", time.Hour, func(context.Context) (string, error) { <-stop; return "", nil })
	w, unread := WorkerOf(d, "acme", nil)
	if got := w.Running(); len(got) != 1 || got[0] != "prune running since 12:01Z" || len(unread) > 1 {
		t.Errorf("while it runs: %q, unread %q; want prune running since 12:01Z", got, unread)
	}
	close(stop)
	r.Wait()
	if w, _ := WorkerOf(d, "acme", nil); len(w.Running()) != 0 || len(w.Background) != 1 {
		t.Errorf("once it ended: running %q, kept %+v; want none running and its run kept", w.Running(), w.Background)
	}
}
