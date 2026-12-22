package unsent

import (
	"os"
	"path/filepath"
	"slices"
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

// Folders is each named project's folder, made where it is not there, and
// any other's that is; a project with none and not named has none made.
//
// What it costs when this fails: a fleet's first unsent event is not told,
// since nothing watched the folder it made, or every folder in skein's
// state gains one.
func TestFoldersAreMadeForTheNamedAndFoundForTheRest(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	if _, err := Hold(state, spec.SpoolEvent{Project: "tidy", Session: "s1", ID: "a", Kind: "turn.start"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(state, "engine"), 0o700); err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(state, "acme", "unsent"), filepath.Join(state, "tidy", "unsent")}
	for range 2 {
		got, err := Folders(state, []string{"acme"})
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("folders %q, %v; want %q", got, err, want)
		}
	}
	if _, err := os.Stat(want[0]); err != nil {
		t.Errorf("acme's folder was not made: %v", err)
	}
	if _, err := os.Stat(filepath.Join(state, "engine", "unsent")); err == nil {
		t.Error("a folder that is no fleet's was given one")
	}
}
