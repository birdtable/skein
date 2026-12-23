package cmd

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// unreleasing is a fleet's holds whose release fails as err says: a writer
// that did not commit in time.
type unreleasing struct {
	spec.HoldRows
	err error
}

func (u unreleasing) ReleaseHolds(context.Context, string, []string, string) ([]string, error) {
	return nil, u.err
}

// An up whose stop holds the Engine's worker could not release is refused
// naming its reason: whom it held down, the step that failed and the error,
// never only how the worker's run ended.
//
// What it costs when this fails: the refusal reads "lift-holds: it ended
// failed", and a person or a test log has nothing to act on, as in a
// drain's race acceptance run.
func TestARefusedReleaseSaysWhomItHeldAndWhy(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, the holds' wiring and con.DryRun()
	failing := errors.New("the fleet's writer did not commit within 10s")
	p, _ := engined(t, nil)
	if err := holdsOf(envDirs(t), "acme").HoldStopped(t.Context(), []string{"builder"}, "operator", fleetNow()); err != nil {
		t.Fatal(err)
	}
	restore := spec.RegisterHolds(func(state string) spec.HoldRows { return unreleasing{memoryHolds(state), failing} })
	t.Cleanup(restore)
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code == 0 || len(p.starts()) != 0 {
		t.Fatalf("up with its release failed: exit %d, starts %v\n%s", code, p.starts(), out)
	}
	says(t, "up", out, "could not release the stops that hold builder down", "taking builder out of the holds", failing.Error())
	if strings.Contains(out, "it ended failed") {
		t.Errorf("the refusal still says only how the worker ended:\n%s", out)
	}
}

// A worker's Command that cannot open the fleet tells its caller why.
//
// What it costs when this fails: the caller is refused with only how
// the worker ended, its reason left in the worker's log.
func TestACommandThatCannotOpenTheFleetSaysWhy(t *testing.T) { //nolint:paralleltest // serial: it reads the worker's acting, the package's own
	newProject(t, parkRoster)
	missing := filepath.Join(isolate.TempDir(t), "skein.toml")
	got := doCommand(context.Background(), missing, spec.EngineCommand{Command: lifeLift, Args: map[string]string{}})
	if got.Code == 0 || len(got.Actions) != 1 || !strings.Contains(got.Actions[0].Reason, "could not open the fleet") || !strings.Contains(got.Actions[0].Reason, missing) {
		t.Errorf("a lift against a roster that is not there answered %+v; want refused, naming the open and the roster", got)
	}
}

// Opening the fleet quietly writes to no stream of the process's: a round's
// lines said while a Command opens the fleet beside it all reach the
// worker's log. A stream swapped for the open took them, or was left
// closed by a second open beside it.
//
// What it costs when this fails: a worker's rounds lose what they say
// while a Command runs, among it the reason a Command failed, and under
// the race detector the swap is a data race.
func TestAQuietOpenTakesNoRoundsLines(t *testing.T) { //nolint:paralleltest // serial: it captures the process's streams
	p := newProject(t, parkRoster)
	const said = 50
	out, _ := capture(t, func() int {
		var wg sync.WaitGroup
		wg.Go(func() {
			for range said {
				ui.Warn("a round's line")
			}
		})
		for range said {
			if fl, _, err := openFleetQuiet(t.Context(), envDirs(t), p.file); fl == nil {
				t.Errorf("the open: %v", err)
			}
		}
		wg.Wait()
		return 0
	})
	if n := strings.Count(out, "a round's line"); n != said {
		t.Errorf("%d of the round's %d lines reached the stream", n, said)
	}
}
