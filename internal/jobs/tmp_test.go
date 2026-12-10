package jobs

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A heavy run gets a TMPDIR of its own under the agent's scratch, and
// once the run ends, killed mid-test among them, that folder is gone with
// the go-build and testkit folders the run left in it, a read-only one
// too; the TMPDIR skein job was given is untouched and set back.
//
// What it costs when this fails: every killed run leaves its build and test
// folders in the user temp folder, 14 GB of them on 25 Nov, and the disk
// fills.
func TestAKilledRunLeavesNoTempFolders(t *testing.T) {
	outer := t.TempDir()
	t.Setenv("TMPDIR", outer)
	dirs := paths.Dirs{State: t.TempDir()}
	var seen string
	killed := func(context.Context, io.Writer, []string, ...func(string) error) (int, error) {
		seen = os.Getenv("TMPDIR")
		for _, d := range []string{"go-build123/b001", "testkit-456"} {
			if err := os.MkdirAll(filepath.Join(seen, d), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(seen, "testkit-456", "f"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(seen, "testkit-456"), 0o500); err != nil {
			t.Fatal(err)
		}
		return 128 + 9, nil // a kill -9 mid-test
	}
	code, err := Hold(context.Background(), killed, Run{Job: "heavy-test", Project: "acme", Agent: "builder-2", Dirs: dirs, Argv: []string{"make", "test"}})
	if code != 137 || err != nil {
		t.Fatalf("exit %d, %v", code, err)
	}
	scratch, err := dirs.Scratch("acme", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(seen, filepath.Join(scratch, "jobs", "heavy-test-")) {
		t.Errorf("the run's TMPDIR was %s, not under %s", seen, scratch)
	}
	if _, err := os.Stat(seen); !os.IsNotExist(err) {
		t.Errorf("the run's TMPDIR is still there: %v", err)
	}
	if left, _ := os.ReadDir(outer); len(left) != 0 {
		t.Errorf("the user temp folder holds %v", left)
	}
	if got := os.Getenv("TMPDIR"); got != outer {
		t.Errorf("TMPDIR is %s after the run, want %s", got, outer)
	}

	// no agent named: the run's own folder is under the TMPDIR given, and goes
	if _, err := Hold(context.Background(), killed, Run{Job: "heavy-test", Argv: []string{"make"}}); err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(seen) != outer {
		t.Errorf("with no agent the run's TMPDIR was %s", seen)
	}
	if left, _ := os.ReadDir(outer); len(left) != 0 {
		t.Errorf("the user temp folder holds %v", left)
	}
}

// A job's cores key reaches the run as GOMAXPROCS and go's -p, after any
// GOFLAGS the run was given, and both are set back once it ends; a job with
// no cores key leaves the environment as it was.
//
// What it costs when this fails: every slot's run takes all the machine's
// cores, four go test runs together make a load of 60 on 15 cores, and the
// Engine's hooks miss their answer (a load of 60 on 15 cores).
func TestAJobsCoresReachItsRunAndAreSetBack(t *testing.T) {
	t.Setenv("GOFLAGS", "-mod=mod")
	t.Setenv("TMPDIR", isolate.TempDir(t))
	var procs, flags string
	look := func(context.Context, io.Writer, []string, ...func(string) error) (int, error) {
		procs, flags = os.Getenv("GOMAXPROCS"), os.Getenv("GOFLAGS")
		return 0, nil
	}
	if _, err := Hold(context.Background(), look, Run{Job: "tests", Argv: []string{"go", "test"}, Cores: 4}); err != nil {
		t.Fatal(err)
	}
	if procs != "4" || flags != "-mod=mod -p=4" {
		t.Errorf("the run saw GOMAXPROCS=%q GOFLAGS=%q", procs, flags)
	}
	if _, set := os.LookupEnv("GOMAXPROCS"); set || os.Getenv("GOFLAGS") != "-mod=mod" {
		t.Errorf("after the run GOMAXPROCS is set: %v, GOFLAGS %q", set, os.Getenv("GOFLAGS"))
	}
	if _, err := Hold(context.Background(), look, Run{Job: "tests", Argv: []string{"go", "test"}}); err != nil {
		t.Fatal(err)
	}
	if procs != "" || flags != "-mod=mod" {
		t.Errorf("a job with no cores changed the run's environment: %q %q", procs, flags)
	}
}
