package cmd

// A person's stop and restart of an Engine of another release, after an
// upgrade or going back: skein speaks that Engine's own door number to end
// it. Every other command stays refused, and names engine restart.

import (
	"context"
	"strings"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// OtherEngineDoor is EngineDoor speaking door number door, for the stop of an
// Engine of another release.
var OtherEngineDoor func(state string, door int) spec.EngineDoor //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// firstStopDoor is the lowest door number whose Engine takes a stop as this
// skein sends it, v0.4.0's.
const firstStopDoor = 16

// runningEngine is the door of the Engine that runs and the fleets it owns.
// other is an Engine of another door, and the door then speaks its number.
func runningEngine(ctx context.Context, state string) (door spec.EngineDoor, owned spec.EngineFleets, other bool, err error) {
	door = EngineDoor(state)
	owned, err = door.Fleets(ctx)
	n, read := spec.EngineSpeaks(err)
	if !read || n < firstStopDoor || OtherEngineDoor == nil {
		return door, owned, false, err
	}
	door = OtherEngineDoor(state, n)
	owned, err = door.Fleets(ctx)
	return door, owned, true, err
}

// putAwayOther is putAway for an Engine of another door, which keeps its rows
// from this skein: what runs is what the launchers of owned hold, and any
// agent refuses the stop. Nothing is paused or stood down over it.
func putAwayOther(ctx context.Context, d paths.Dirs, o EngineStopOptions, owned []spec.EngineFleet) int {
	first := "; " + reasons.RestartEngine() + " runs this release's Engine and touches no agent, and then it can be stopped"
	if o.Park || o.WithAgents {
		return ending.As(ending.Refused, ui.End(ui.Refused("the Engine was not stopped: it is of another release, over which no agent is paused or stopped"+first).Because(reasons.CauseDoorMismatch)))
	}
	var busy []string
	for _, f := range owned {
		held, err := heldByLaunchers(ctx, d, f)
		if err != nil {
			return ending.As(ending.Failed, ui.Die("the Engine was not stopped: what %s runs could not be read: %v%s", f.Name, err, first))
		}
		if len(held) > 0 {
			busy = append(busy, f.Name+"'s "+strings.Join(held, ", "))
		}
	}
	if len(busy) > 0 {
		return stillRuns("still running: " + strings.Join(busy, "; ") + first)
	}
	con.Info("%s", con.Note("the Engine is of another release, so what runs was read from the launchers of its fleets alone"))
	return 0
}

// heldByLaunchers is each agent of f that a launcher its roster names holds.
func heldByLaunchers(ctx context.Context, d paths.Dirs, f spec.EngineFleet) ([]string, error) {
	t, _, err := treeOr(d, f.File, rostertree.LoadKept) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if err != nil {
		return nil, err
	}
	l, err := projectLaunchers(d, t)
	if err != nil {
		return nil, err
	}
	held, err := l.List(ctx, f.Name)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(held))
	for _, h := range held {
		names = append(names, h.Agent)
	}
	return names, nil
}

// lastBuild is the build of the Engine's last run, or of the one that goes
// on, "" where its record does not say.
func lastBuild(state string) string {
	if EngineTraces == nil {
		return ""
	}
	s, _, err := EngineTraces(state).LastStop()
	if err != nil {
		return ""
	}
	return s.Build
}

// releases is what a restart adds to its last line: the release that runs now
// and the one it ended, "" where they are one or the record does not say.
func releases(state, ended string, other bool) string {
	runs := lastBuild(state)
	switch {
	case runs == "" || runs == ended:
		return ""
	case ended != "":
		return ", " + runs + " now and " + ended + " ended"
	case other:
		return ", " + runs + " now and an older release ended"
	}
	return ""
}

// wasOther is what a stop adds to its last line where it ended an Engine of
// another release.
func wasOther(state string, other bool) string {
	if b := lastBuild(state); other && b != "" {
		return "; the one stopped was " + b
	}
	return ""
}
