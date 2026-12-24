package cmd

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// engine restart leaves its mark before the Engine is told to stop, says in it
// that it is over where the start failed, and takes it out where the Engine
// refused the stop; engine stop takes out one a failed restart left, and a
// dry run leaves none.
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
		again, dry, fails, refused bool
		want                       []string
	}{
		"restart":                   {again: true, want: []string{"mark", "stop"}},
		"restart, its start fails":  {again: true, fails: true, want: []string{"mark", "stop", "over"}},
		"restart, the stop refused": {again: true, refused: true, want: []string{"mark", "stop", "clear"}},
		"restart, dry":              {again: true, dry: true},
		"stop":                      {want: []string{"stop", "clear"}},
	} {
		var did []string
		refuse := c.refused
		door := stopDoor()
		stop := door.applied
		door.applied = func(c spec.EngineCommand) (spec.EngineApplied, bool) {
			if !slices.Contains(did, "stop") {
				did = append(did, "stop")
			}
			if refuse {
				return spec.EngineApplied{ID: c.ID, Code: ending.Code(ending.NotReady), Actions: []spec.EngineAction{{Action: c.Command, Outcome: spec.EngineActionRefused, Reason: "no"}}}, true
			}
			return stop(c)
		}
		unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
		if c.fails {
			unit.startErr = errors.New("no session")
		}
		engineHere(t, door, unit)
		swap(t, &MarkEngineRestart, func(string, time.Time) error { did = append(did, "mark"); return nil })
		swap(t, &EndEngineRestart, func(string, time.Time) error { did = append(did, "over"); return nil })
		swap(t, &ClearEngineRestart, func(string) error { did = append(did, "clear"); return nil })
		dryRun(t, c.dry)
		out, code := capture(t, func() int { return engineStop(t.Context(), d, "", c.again, EngineStopOptions{}) })
		if ran := c.again && !c.dry && !c.refused; (unit.restarts == 1) != ran {
			t.Errorf("%s: %d restarts of the unit, want it stopped, then started %v", name, unit.restarts, ran)
		}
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

// A restart whose old Engine still holds its lock past the wait says it is
// still ending, which command shows it and what starts the new one, and that
// it is safe to try again; its mark is over, since nothing starts the new one
// by itself.
//
// What it costs when this fails: a person reads that the restart failed and
// is not to be tried again, while the old Engine ends and nothing says so.
func TestARestartSaysTheOldEngineIsStillEnding(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, the wait and the mark
	newProject(t, asleepRoster)
	swap(t, &loginServiceHere, true)
	swap(t, &engineStopWait, 200*time.Millisecond)
	d := envDirs(t)
	d.State = isolate.TempDir(t)
	path := filepath.Join(d.State, spec.EngineLockName)
	held, err := lock.Take(path, path+".note")
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	for _, unit := range []bool{true, false} {
		over := false
		engineHere(t, stopDoor(), &fakeEngineUnit{job: spec.ServiceJob{Installed: unit, Phase: spec.PhaseRunning}})
		swap(t, &MarkEngineRestart, func(string, time.Time) error { return nil })
		swap(t, &EndEngineRestart, func(string, time.Time) error { over = true; return nil })
		dryRun(t, false)
		out, code := capture(t, func() int { return engineStop(t.Context(), d, "", true, EngineStopOptions{}) })
		if code != ending.Code(ending.NotReady) || !strings.Contains(out, "the Engine is still ending") || !strings.Contains(out, "skein engine start starts the new one then") {
			t.Errorf("unit %t: exit %d, want %d, saying the old one is still ending:\n%s", unit, code, ending.Code(ending.NotReady), out)
		}
		if says := strings.Contains(out, "by itself"); says || !over {
			t.Errorf("unit %t: says a unit starts it %t, the mark over %t:\n%s", unit, says, over, out)
		}
	}
}
