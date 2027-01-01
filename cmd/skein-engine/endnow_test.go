//go:build cgo

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// TestTheHelperRunsOnlyWhenRerun is the child of the tests that rerun this
// binary, and passes at once in any other run. Given engineOwns and a state
// folder it is ownAndWait; given agentsProcess and a file it is waitAsAgents;
// given recordingEngine and two files it is runRecording;
// given a folder, it commits a fact to acme's database under it, and ends
// itself with the database open.
func TestTheHelperRunsOnlyWhenRerun(t *testing.T) {
	t.Parallel()
	args, ok := testkit.Helper()
	if !ok {
		return
	}
	if args[0] == engineOwns {
		ownAndWait(t, args[1])
		return
	}
	if args[0] == agentsProcess {
		waitAsAgents(t, args[1])
		return
	}
	if args[0] == recordingEngine {
		runRecording(t, args[1], args[2])
		return
	}
	root := args[0]
	db, err := databases{dirs: paths.Dirs{Home: root, State: root, Config: root}}.Fleet(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	w := db.(storeFleet).w //nolint:forcetypeassert // Fleet makes no other
	if err := w.Put(t.Context(), []spec.Fact{{Entity: "hub", Field: "state", Value: "idle", Source: "hooks",
		At: time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)}}, "hooks", "1"); err != nil {
		t.Fatal(err)
	}
	fmt.Println("committed") //nolint:forbidigo // the child's own output, which the parent reads
	if len(args) > 1 {
		flushLog = func() { <-make(chan struct{}) } // a log whose pipe another process holds open
	}
	endNow(false, os.Exit, killed)
}

// An Engine that ends with a database open is gone at once, and the next one
// opens that database with every committed row.
//
// What it costs when this fails: the Engine that gives up on a close stays,
// or what it had committed is lost.
func TestAnEngineEndedWithADatabaseOpenLeavesEveryCommittedRow(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	code, out, err := testkit.Rerun(ctx, 1<<20, root)
	if code == 0 || !strings.Contains(string(out), "committed") {
		t.Fatalf("the child: code %d, %v, %q: want it killed after it committed", code, err, out)
	}
	b := databases{dirs: paths.Dirs{Home: root, State: root, Config: root}}
	db, err := b.Fleet(t.Context(), "acme")
	if err != nil {
		t.Fatalf("the database it left does not open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	got, err := db.(storeFleet).w.Query(t.Context(), spec.ViewFacts, nil, spec.Page{}) //nolint:forcetypeassert // as above
	if err != nil || len(got.Rows) != 1 {
		t.Errorf("the facts: %v (%v), want the one committed", got.Rows, err)
	}
}

// A day log that never finishes writing does not hold the end: its stop waits
// for the end of a pipe, which a child that inherited it can hold open.
//
// What it costs when this fails: the Engine that gives up on a close stays
// all the same, waiting on its log.
func TestAnEngineWhoseLogNeverFlushesStillEnds(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	code, out, err := testkit.Rerun(ctx, 1<<20, root, "stuck-log")
	if ctx.Err() != nil || code == 0 || !strings.Contains(string(out), "committed") {
		t.Fatalf("the child: code %d, %v, %q: want it killed after it committed", code, err, out)
	}
}

// An end that was asked for and is cut exits 0 where the login unit started the
// Engine, so launchd and systemd leave it stopped; an exit that does not return
// is killed. An end nobody asked for, and one of an Engine started by hand, is
// a kill, after which a unit starts it again.
//
// What it costs when this fails: an Engine a person stopped comes back by
// itself with its fleets, or one that crashed stays down.
func TestACutEndIsCleanOnlyWhereAUnitWouldUndoTheStop(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		by    string
		asked bool
		stuck bool
		want  []string
	}{
		"the unit's, asked":              {by: spec.EngineStartedByService, asked: true, want: []string{"exit 0"}},
		"the unit's, whose exit is held": {by: spec.EngineStartedByService, asked: true, stuck: true, want: []string{"exit 0", "kill"}},
		"the unit's, not asked":          {by: spec.EngineStartedByService, want: []string{"kill"}},
		"by hand":                        {by: spec.EngineStartedByHand, asked: true, want: []string{"kill"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			did, gone := make(chan string, 8), make(chan struct{})
			t.Cleanup(func() { close(gone) })
			ends := func(what string, held bool) {
				did <- what
				if !held {
					did <- "" // the process is gone
				}
				<-gone
			}
			clean := cleanly(c.by, c.asked)
			go endNow(clean, func(code int) { ends(fmt.Sprintf("exit %d", code), c.stuck) }, func() { ends("kill", false) })
			var got []string
			for what := range did {
				if what == "" {
					break
				}
				got = append(got, what)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("it ended by %q, want %q", got, c.want)
			}
		})
	}
}

// A run that fails as it stops, its end asked for, exits 0 to its login unit;
// one that stops because it failed, one that found another Engine running, and
// one started by hand keep their own code.
//
// What it costs when this fails: an Engine a person stopped comes back by
// itself with its fleets, or one that failed stays down.
func TestAnAskedEndThatFailsIsCleanToItsUnit(t *testing.T) {
	t.Parallel()
	asked, cancel := context.WithCancel(t.Context())
	cancel()
	failed := process.Run(asked, process.Config{Folder: isolate.TempDir(t), Databases: noMachine{}})
	alone := process.Run(t.Context(), process.Config{Folder: isolate.TempDir(t), Databases: noMachine{}})
	if failed == nil || alone == nil {
		t.Fatalf("the runs ended on %v and %v, want an error each", failed, alone)
	}
	for name, c := range map[string]struct {
		err  error
		by   string
		want int
	}{
		"asked, the unit's":     {failed, spec.EngineStartedByService, 0},
		"asked, by hand":        {failed, spec.EngineStartedByHand, 1},
		"not asked, the unit's": {alone, spec.EngineStartedByService, 1},
		"another runs":          {process.ErrRunning, spec.EngineStartedByService, busy},
		"in time":               {nil, spec.EngineStartedByService, 0},
	} {
		if got := codeOf(c.err, c.by); got != c.want {
			t.Errorf("%s: exit %d, want %d (%v)", name, got, c.want, c.err)
		}
	}
}

// noMachine is databases whose machine's one does not open.
type noMachine struct{ process.Databases }

func (noMachine) Machine(context.Context) (process.MachineDatabase, error) {
	return nil, errors.New("no space left")
}
