package agentdir

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A folder weighs its files, is as new as its newest file, names each
// repository in it, and goes whole with its read-only folders (#3475); a
// folder not there lists nothing.
func TestWeighAndRemove(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for _, f := range []string{"a.txt", "clone/.git/HEAD", "wt/.git", "mod/m@v1/go.mod"} {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("1234"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{filepath.Join(dir, "mod", "m@v1"), filepath.Join(dir, "mod")} {
		if err := os.Chmod(d, 0o555); err != nil {
			t.Fatal(err)
		}
	}
	w, err := Weigh(dir)
	if err != nil || w.Bytes < 16 || !w.Touched.Equal(at) || !slices.Equal(w.Repos, []string{filepath.Join(dir, "clone"), filepath.Join(dir, "wt")}) {
		t.Fatalf("%+v %v", w, err)
	}
	if err := Remove(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
	if ents, err := List(dir); ents != nil || err != nil {
		t.Errorf("a folder not there: %v %v", ents, err)
	}
}

// When the Engine's prune last ran is kept in skein's state: none yet is
// zero, a mark reads back to the second, and a file that is not a time is an
// error, never zero.
func TestThePruneMarksWhenItRan(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	if at, err := LastPruned(state); err != nil || !at.IsZero() {
		t.Fatalf("none yet: %v %v", at, err)
	}
	at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	if err := MarkPruned(state, at); err != nil {
		t.Fatal(err)
	}
	if got, err := LastPruned(state); err != nil || !got.Equal(at) {
		t.Errorf("read back %v %v, want %v", got, err, at)
	}
	if err := os.WriteFile(filepath.Join(state, pruned), []byte("yesterday\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LastPruned(state); err == nil {
		t.Error("a file that is not a time read as one")
	}
}
