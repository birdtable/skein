package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The grace is machine.toml's, read again each time, and a job is seen
// while it holds its slot and no longer; with no file, the grace is the
// default and no job runs.
//
// What it costs when this fails: a change to the grace waits for a restart
// that never comes, or the Engine stops under a job and its run is lost.
func TestTheRestReadsTheMachineFile(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, Config: filepath.Join(root, "config"), State: filepath.Join(root, "state")}
	after, runs := restAfter(d), jobRuns(d)
	is := func(when string, grace time.Duration, job string) {
		t.Helper()
		if got, err := runs(); after() != grace || got != job || err != nil {
			t.Errorf("%s: %s and job %q (%v), want %s and %q", when, after(), got, err, grace, job)
		}
	}
	is("no file", roster.DefaultRestAfter, "")
	path, err := machine.ConfigPath(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[engine]\nrest_after = \"20s\"\n[jobs.check]\nslots = 1\nmatch = [\"task check\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	is("no job", 20*time.Second, "")
	dir, err := jobs.Dir(d, "check")
	if err != nil {
		t.Fatal(err)
	}
	held, err := jobs.Acquire(t.Context(), jobs.Spec{Dir: dir, Slots: 1})
	if err != nil {
		t.Fatal(err)
	}
	is("a job runs", 20*time.Second, "check")
	if err := held.Release(); err != nil {
		t.Fatal(err)
	}
	is("the job ended", 20*time.Second, "")
}
