package cmd

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// engine restart leaves its mark before the Engine is told to stop, and
// takes it out where the stop or the start failed; a dry run and engine stop
// leave none.
//
// What it costs when this fails: tool calls made in a restart are refused as
// for a stopped Engine and their agents stop work, or one stopped on
// purpose reads as coming back.
func TestAnEngineRestartLeavesItsMarkBeforeTheStop(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd and the mark
	newProject(t, asleepRoster)
	swap(t, &loginServiceHere, true)
	d := envDirs(t)
	d.State = isolate.TempDir(t) // there, so the lock in it is read as free
	for name, c := range map[string]struct {
		again, dry, fails bool
		want              []string
	}{
		"restart":                  {again: true, want: []string{"mark", "stop"}},
		"restart, its start fails": {again: true, fails: true, want: []string{"mark", "stop", "clear"}},
		"restart, dry":             {again: true, dry: true},
		"stop":                     {want: []string{"stop"}},
	} {
		var did []string
		door := stopDoor()
		stop := door.applied
		door.applied = func(c spec.EngineCommand) (spec.EngineApplied, bool) {
			if !slices.Contains(did, "stop") {
				did = append(did, "stop")
			}
			return stop(c)
		}
		unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
		if c.fails {
			unit.startErr = errors.New("no session")
		}
		engineHere(t, door, unit)
		swap(t, &MarkEngineRestart, func(string, time.Time) error { did = append(did, "mark"); return nil })
		swap(t, &ClearEngineRestart, func(string) error { did = append(did, "clear"); return nil })
		dryRun(t, c.dry)
		out, code := capture(t, func() int { return engineStop(t.Context(), d, "", c.again, EngineStopOptions{}) })
		if !slices.Equal(did, c.want) {
			t.Errorf("%s: did %v, want %v, exit %d:\n%s", name, did, c.want, code, out)
		}
	}
}

// awaits is a door whose Await says err and counts itself.
type awaits struct {
	*fakeDoor
	err    error
	waited int
}

func (a *awaits) Await(context.Context, time.Time) error { a.waited++; return a.err }

// A send that finds a planned restart waits for the Engine and goes on once
// it answers; one still away at the end of the wait is a refusal that is
// safe to try again; with no fresh mark, or one taken out while it waited,
// the send goes on at once, as for any Engine that is down.
//
// What it costs when this fails: a note sent in a restart is lost with a
// refusal that says to tell a person, or every send with the Engine down
// waits ten seconds first.
func TestASendWaitsOutAPlannedRestart(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and EngineTraces
	state := isolate.TempDir(t)
	for name, c := range map[string]struct {
		marks  []bool // what each look at the mark finds
		err    error
		waited int
		code   int
	}{
		"it comes back":           {marks: []bool{true}, waited: 1},
		"it does not":             {marks: []bool{true, true}, err: spec.ErrEngineDown, waited: 1, code: ending.Code(ending.NotReady)},
		"its start failed":        {marks: []bool{true, false}, err: spec.ErrEngineDown, waited: 1},
		"no restart is under way": {marks: []bool{false}, err: spec.ErrEngineDown},
	} {
		door := &awaits{fakeDoor: &fakeDoor{}, err: c.err}
		swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
		looks := 0
		swap(t, &EngineTraces, func(string) spec.EngineTraces {
			return engineLeft{back: func() bool { looks++; return c.marks[min(looks, len(c.marks))-1] }}
		})
		out, code := capture(t, func() int { return OutwaitsRestart(t.Context(), state) })
		if code != c.code || door.waited != c.waited {
			t.Errorf("%s: exit %d after %d waits, want %d after %d:\n%s", name, code, door.waited, c.code, c.waited, out)
		}
		if said := strings.Contains(out, "reason: engine_restarting · retry: safe"); said != (c.code != 0) {
			t.Errorf("%s: says it restarts: %v:\n%s", name, said, out)
		}
	}
}
