package reaper_test

import (
	"os"
	"slices"
	"strconv"
	"testing"

	gp "github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest/reaper"
	"github.com/birdtable/skein/internal/tooling/isolate"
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
