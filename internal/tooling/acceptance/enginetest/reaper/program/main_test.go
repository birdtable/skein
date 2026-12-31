package main

import (
	"os"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest/reaper"
)

func TestMain(m *testing.M) {
	code, err := testkit.Main(m)
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// The program refuses a command line that names no pid and folder.
//
// What it costs when this fails: a reaper started wrong exits 0, and its
// caller takes the run for watched.
func TestACommandLineWithNoPidAndFolderIsRefused(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {"1"}, {"x", "folder"}} {
		if got := reaper.Program.Run(args...); got.Code < 1 { // -1 is a build that failed
			t.Errorf("%q: exit 0, want a refusal", args)
		}
	}
}
