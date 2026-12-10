package unsent

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Waiting counts the events kept across projects and dates the oldest,
// leaving a refused one out.
func TestWaitingCountsWhatIsKeptAndDatesTheOldest(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	if n, _, err := Waiting(state); err != nil || n != 0 {
		t.Fatalf("none kept: %d, %v", n, err)
	}
	old := time.Now().Add(-time.Hour)
	for _, e := range []spec.SpoolEvent{
		{Project: "acme", Session: "s1", ID: "a", Kind: "turn.start"},
		{Project: "acme", Session: "s1", ID: "b", Kind: "turn.start"},
		{Project: "tidy", Session: "s2", ID: "c", Kind: "turn.start"},
	} {
		if _, err := Hold(state, e); err != nil {
			t.Fatal(err)
		}
	}
	oldest := filepath.Join(state, "tidy", folder, "s2,c"+ending)
	if err := os.Chtimes(oldest, old, old); err != nil {
		t.Fatal(err)
	}
	aside := filepath.Join(state, "acme", folder, "s9,z"+refused)
	if err := os.WriteFile(aside, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	n, at, err := Waiting(state)
	if err != nil || n != 3 || !at.Equal(old.Truncate(time.Nanosecond)) && at.Sub(old).Abs() > time.Second {
		t.Errorf("waiting = %d, %v, %v; want 3 and %v", n, at, err, old)
	}
}
