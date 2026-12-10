package statusread

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
