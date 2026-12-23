package agentdir

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// An agent's former names are kept in its folder, the last first, and go with it: one
// never renamed has none, a rename made again keeps its name once, and a file that does
// not read is an error, never no names.
//
// What it costs when this fails: a renamed agent's brief finds no line it left off at.
func TestTheFormerNamesGoWithTheFolder(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 20, 12, 39, 0, 0, time.UTC)
	state := isolate.TempDir(t)
	from, to := filepath.Join(state, "builder-2"), filepath.Join(state, "builder-3")
	if err := KeepFormer(from, "builder-2", at); err != nil {
		t.Fatalf("no folder: %v", err)
	}
	if err := os.Mkdir(from, 0o700); err != nil {
		t.Fatal(err)
	}
	if names, err := FormerNames(from); names != nil || err != nil {
		t.Errorf("never renamed: %v %v", names, err)
	}
	for _, step := range []struct {
		name string
		at   time.Time
	}{{"builder", at.Add(-time.Hour)}, {"builder-2", at.Add(-time.Minute)}, {"builder-2", at}} {
		if err := KeepFormer(from, step.name, step.at); err != nil {
			t.Fatal(err)
		}
	}
	if err := Move(from, to); err != nil {
		t.Fatal(err)
	}
	want := []Former{{"builder-2", at}, {"builder", at.Add(-time.Hour)}}
	if names, err := FormerNames(to); err != nil || !slices.Equal(names, want) {
		t.Errorf("%v %v, want %v", names, err, want)
	}
	if err := os.WriteFile(filepath.Join(to, former), []byte("builder-2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if names, err := FormerNames(to); err == nil {
		t.Errorf("a file that does not read: %v and no error", names)
	}
	if err := KeepFormer(to, "builder-3", at); err == nil {
		t.Error("a file that does not read was written over")
	}
}
