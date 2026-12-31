package reaper_test

import (
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest/reaper"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

func TestMain(m *testing.M) {
	code, err := testkit.Main(m)
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// A sweep ends what runs from its folder, and nothing from another.
//
// What it costs when this fails: a test run leaves its Engine behind, or ends
// a program that is not its own.
func TestASweepEndsWhatRunsFromItsFolderAlone(t *testing.T) {
	t.Parallel()
	folder, other := isolate.TempDir(t), isolate.TempDir(t)
	// a reaper watching this test binary sits until it is ended
	program := reaper.Program.Install(t, folder, "sitter")
	tree, err := gp.Start(gp.Detached{Path: program, Args: []string{strconv.Itoa(os.Getpid()), other}, Env: testkit.Clean(os.Environ()), Breakaway: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = tree.Leader.Wait() })
	if ended, err := reaper.Sweep(other, 0); err != nil || len(ended) != 0 {
		t.Errorf("a sweep of another folder ended %v (%v), want none", ended, err)
	}
	if ended, err := reaper.Sweep(folder, 0); err != nil || !slices.Equal(ended, []int{tree.Leader.Pid()}) {
		t.Errorf("a sweep of the folder ended %v (%v), want %d", ended, err, tree.Leader.Pid())
	}
}

// A sweep's end that finds its process gone since the listing is no failure,
// and one that says so of a process still there is, naming it.
//
// What it costs when this fails: a run is red for a process that ended by
// itself, or green with one left running.
func TestASweepTakesAProcessGoneSinceTheListingForEnded(t *testing.T) {
	t.Parallel()
	folder := isolate.TempDir(t)
	program := reaper.Program.Install(t, folder, "sitter")
	tree, err := gp.Start(gp.Detached{Path: program, Args: []string{strconv.Itoa(os.Getpid()), isolate.TempDir(t)}, Env: testkit.Clean(os.Environ()), Breakaway: true})
	if err != nil {
		t.Fatal(err)
	}
	gone := standin.Note(tree.Leader.Pid())
	if _, err := gone.End(time.Second); err != nil {
		t.Fatal(err)
	}
	_, _ = tree.Leader.Wait() // ended above
	for _, went := range []error{gp.ErrStale, gp.ErrNoProcess} {
		end := func(time.Duration) (gp.TreeEnd, error) { return gp.TreeEnd{}, went }
		if _, err := reaper.EndNoted(gone, program, end, time.Second); err != nil {
			t.Errorf("an ended process, %v: %v, want no failure", went, err)
		}
		_, err := reaper.EndNoted(standin.Note(os.Getpid()), "still-here", end, 100*time.Millisecond)
		if !errors.Is(err, went) || !strings.Contains(err.Error(), "still-here") || !strings.Contains(err.Error(), strconv.Itoa(os.Getpid())) {
			t.Errorf("a process still there, %v: %v, want it red, naming the pid and program", went, err)
		}
	}
}
