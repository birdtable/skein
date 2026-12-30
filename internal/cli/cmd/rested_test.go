package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet's loop that is the first since the Engine stopped by itself reads
// nothing and starts nobody while nothing moved, and tells the Engine that it
// has nothing to do; where its roster was edited since the stop it makes its
// round at once, as it does after any other stop.
//
// What it costs when this fails: a person's one command has every fleet read
// for nothing, or the Engine never stops by itself again; or a roster edited
// while it was down is not read.
func TestAFleetsLoopAfterTheEnginesOwnStopReadsOnlyWhatMoved(t *testing.T) {
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	p.worktree(t, "hub")
	dryRun(t, false)
	if err := ensurePlugin(envDirs(t)); err != nil {
		t.Fatal(err)
	}
	file, err := filepath.Abs(p.file)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(engineFleetVar, "")
	vars := engine.WorkerEnv(os.Environ(), spec.Fleet{Name: "acme"}, engineFleetVar) // not a child's environment
	kept := make(chan *engine.Rounds, 2)                                             // each loop's own, so its first round is that loop's
	swap(t, &LoopRounds, func(fleet string, made *engine.Rounds) *engine.Rounds {
		if fleet != "acme" {
			t.Errorf("the rounds of %q are measured, want acme's", fleet)
		}
		kept <- made
		return made
	})
	first := func(rested time.Time) (r spec.EngineRound) {
		out, _ := capture(t, func() int {
			ctx, cancel := context.WithTimeout(environ.With(t.Context(), filepath.Dir(file), vars), time.Minute)
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- FleetLoop(ctx, spec.Fleet{Name: "acme", File: file, Kept: true, RestedAt: rested}) }()
			var measured *engine.Rounds
			for r.Why == "" {
				select {
				case measured = <-kept:
				case err := <-done:
					t.Errorf("the loop ended before its first round: %v", err)
					return 0
				case <-time.After(10 * time.Millisecond):
					if ended := measured.Last(); len(ended) > 0 {
						r = ended[0]
					}
				}
			}
			cancel()
			if err := <-done; err != nil {
				t.Errorf("a loop told to end: %v", err)
			}
			return 0
		})
		if t.Failed() {
			t.Fatalf("it wrote:\n%s", out)
		}
		return r
	}
	started := func() bool { return strings.Contains(strings.Join(lines(t), "\n"), "started hub") }

	// the roster was written just now, so a stop in a minute is after it
	if r := first(time.Now().Add(time.Minute)); r.Why != restedWhy || r.Waits+r.Failed != "" || started() {
		t.Errorf("nothing moved: the first round was %+v and hub started %v, want none made", r, started())
	}
	if r := first(time.Now().Add(-time.Hour)); r.Why != "the rounds started" || !started() {
		t.Errorf("the roster edited since: the first round was %+v and hub started %v, want hub's start; the ledger holds %q", r, started(), lines(t))
	}
}

// What moved since the stop is a line of the fleet's ledger that is not the
// Engine's own of its down time.
//
// What it costs when this fails: a start made while the Engine was down is
// not read, or the line each start of the Engine writes reads the fleet.
func TestTheEnginesOwnLineOfItsDownTimeIsNoMove(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, fmt.Sprintf(twoAgents, 1))
	fl, _, err := openFleetQuiet(t.Context(), envDirs(t), p.file)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(time.Minute)
	for _, c := range []struct{ action, want string }{{"", ""}, {ledger.Gap, ""}, {ledger.Started, "changed: hub started"}} {
		if c.action != "" {
			if err := ledger.Append(envDirs(t), ledger.Line{At: at.Add(time.Second), Project: "acme", Agent: "hub", Action: c.action, Reason: "a test's"}); err != nil {
				t.Fatal(err)
			}
		}
		if got := fl.movedSince(at); got != c.want {
			t.Errorf("after a line of %q: %q, want %q", c.action, got, c.want)
		}
	}
}
