package worker

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// The Engine of TestAKilledEngineLeavesNoWorker, in a process of its own:
// given the worker's program and the two files the worker writes, it keeps
// one fleet until it is killed.
func TestTheEngineThatIsKilled(t *testing.T) {
	t.Parallel()
	var args []string
	if i := slices.Index(os.Args, "--"); i >= 0 {
		args = os.Args[i+1:]
	}
	if len(args) != 3 {
		return // run without them it keeps nothing: TestAKilledEngineLeavesNoWorker gives them
	}
	f := fleetIn(t, filepath.Dir(args[1]), "a")
	err := Run(t.Context(), spec.Workers{
		Program: args[0],
		Args:    func(f spec.Fleet) []string { return []string{f.Name} },
		Env: func(spec.Fleet) []string {
			return append(testkit.Clean(os.Environ()), "SKEIN_STANDIN_WORKER_RUNS="+args[1], "SKEIN_STANDIN_WORKER_PID="+args[2])
		},
		Fleets: func() ([]spec.Fleet, error) { return []spec.Fleet{f}, nil },
		Every:  time.Second, Again: time.Second, Grace: 10 * time.Second,
	})
	t.Errorf("Run returned: %v", err)
}

// An Engine that is killed takes its workers with it: nothing of Run's runs
// after a kill, so the system has to end them.
//
// What it costs when this fails: a killed Engine's workers stay, holding
// their memory and their fleet's database, and the next Engine starts a
// second worker beside each.
func TestAKilledEngineLeavesNoWorker(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	runs, pidFile := filepath.Join(dir, "runs"), filepath.Join(dir, "pid")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.Create(filepath.Join(dir, "engine.out"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	engine, err := gp.Start(gp.Detached{
		Path: self, Args: []string{"-test.run=^TestTheEngineThatIsKilled$", "--", standin.Place(t, dir, "worker"), runs, pidFile},
		Dir: dir, Env: testkit.Clean(os.Environ()), Output: out,
	})
	if err != nil {
		t.Fatalf("start the Engine: %v", err)
	}
	t.Cleanup(func() { _ = gp.Stop(engine.ID) })
	within := func(what string, ok func() bool) {
		t.Helper()
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for by := time.Now().Add(30 * time.Second); !ok(); <-tick.C {
			if time.Now().After(by) {
				said, _ := os.ReadFile(out.Name())
				t.Fatalf("%s did not come within 30 s; the Engine said:\n%s", what, said)
			}
		}
	}
	var worker int
	within("the worker", func() bool {
		b, _ := os.ReadFile(pidFile)
		worker, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		return worker > 0
	})
	running := standin.Note(worker)
	t.Cleanup(func() {
		if _, err := running.End(5 * time.Second); errors.Is(err, standin.ErrStartUnread) {
			t.Error(err)
		}
	})
	// The leader alone, as a crash or a kill -9 ends it.
	if err := engine.Leader.Kill(); err != nil {
		t.Fatalf("kill the Engine: %v", err)
	}
	_, _ = engine.Leader.Wait()
	within("the end of the killed Engine's worker", func() bool { return proc.Alive(worker, "") == spec.No })
}
