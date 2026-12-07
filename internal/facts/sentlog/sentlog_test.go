package sentlog

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
)

var at = time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)

func TestMain(m *testing.M) {
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.Keep("SENTLOG_PATH", "SENTLOG_N"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// Two writers adding at once count both: every Add is seen by the next. Each
// Add opens the file itself, so the flock is what orders them, as it does for
// two hook processes.
//
// Contract relied on: the rate guard's count is exact across a sender's
// concurrent hooks; without the flock, writes overwrite.
func TestConcurrentAddsCountBoth(t *testing.T) {
	path := filepath.Join(t.TempDir(), File)
	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() {
			if _, err := Add(t.Context(), path, "hub", at, time.Hour, 1000); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	n, err := Add(t.Context(), path, "hub", at, time.Hour, 1000)
	if err != nil || n != 40 {
		t.Errorf("counted %d, want 40 (%v)", n, err)
	}
}

// The window and the limit: an Add counts what is inside the window, adds
// itself only under the limit, and counts each receiver apart.
//
// Contract relied on: a refused message is not counted, so a batch that
// waits is allowed through when the window passes.
func TestAddCountsWithinTheWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents", "b", File)
	for i := range 3 {
		if n, err := Add(t.Context(), path, "hub", at.Add(time.Duration(i)*time.Minute), 10*time.Minute, 3); err != nil || n != i {
			t.Fatalf("add %d counted %d (%v)", i, n, err)
		}
	}
	if n, _ := Add(t.Context(), path, "hub", at.Add(3*time.Minute), 10*time.Minute, 3); n != 3 {
		t.Errorf("at the limit: %d", n)
	}
	if n, _ := Add(t.Context(), path, "hub", at.Add(4*time.Minute), 10*time.Minute, 3); n != 3 {
		t.Errorf("a refused add was counted: %d", n)
	}
	if n, _ := Add(t.Context(), path, "e2e", at.Add(4*time.Minute), 10*time.Minute, 3); n != 0 {
		t.Errorf("another receiver: %d", n)
	}
	if n, _ := Add(t.Context(), path, "hub", at.Add(11*time.Minute), 10*time.Minute, 3); n != 1 {
		t.Errorf("after the window only the last two minutes remain: %d", n)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode())
	}
}

// A corrupt file is read as empty and rewritten, and an unwritable path is
// an error.
//
// Contract relied on: the guard fails open on a log it can't read.
func TestCorruptIsEmptyAndRewritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), File)
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := Add(t.Context(), path, "hub", at, time.Hour, 5); err != nil || n != 0 {
		t.Fatalf("%d %v", n, err)
	}
	if n, _ := Add(t.Context(), path, "hub", at.Add(time.Minute), time.Hour, 5); n != 1 {
		t.Errorf("rewritten log: %d", n)
	}
	if _, err := Add(t.Context(), filepath.Join(path, "x"), "hub", at, time.Hour, 5); err == nil {
		t.Error("an unwritable path was no error")
	}
}
