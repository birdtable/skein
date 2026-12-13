package cmd

// No fleet runs without the Engine: every Command a command hands the
// Engine for a fleet leaves the fleet kept by it for rounds, so a fleet
// whose agents run is never on call alone, with no round to wake, stand
// down or start them again. The Command is applied first, by the worker on
// call where the Engine keeps none of the fleet's, and the fleet is handed
// over once it is taken: a worker just started would plan its first round
// beside it. A fleet the Engine keeps with another roster is refused before
// anything is applied. Only up's hand-over has the rounds start the roster:
// a fleet kept for any other command is kept with roundsVar, and its
// rounds start no agent afresh, so a start brings up the agent it names.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// roundsVar, set to roundsNamed in a kept fleet's worker environment, is a
// fleet the Engine keeps for a command other than up: its rounds start no
// agent afresh. Unset, as up keeps a fleet, they start the roster.
const (
	roundsVar   = "SKEIN_ENGINE_ROUNDS"
	roundsNamed = "named"
)

// keptFor is what the Engine keeps this worker's fleet for: roundsVar's
// value. A test seam.
var keptFor = func() string { return os.Getenv(roundsVar) } //nolint:gochecknoglobals,forbidigo // test seam: what the Engine keeps this worker's fleet for

// unkept is fl as the Engine would keep it for up, or for another command,
// to hand over once its Command is taken, or nil where it keeps fl so
// already: by name and roster, so another caller's environment hands
// nothing again, and an up hands a fleet kept for another command again
// without roundsVar, and nil for a crew with no roster. err where the
// Engine's list can't be read, or keeps fl's name with another roster.
func unkept(ctx context.Context, fl *crew, up bool) (*spec.Fleet, bool, error) {
	if fl.Roster == nil { // a Command for no roster's fleet: nothing to keep
		return nil, false, nil
	}
	list, err := fleets(fl.Dirs)
	if err != nil {
		return nil, false, err
	}
	have, err := list.Read(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("could not read whether the Engine keeps %s for rounds, so nothing was handed to it: %w", fl.Roster.Project, err)
	}
	f := spec.Fleet{Name: fl.Roster.Project, File: rosterPath(fl.Roster), Env: workerEnv(fl.Dirs)}
	if !up {
		f.Env[roundsVar] = roundsNamed
	}
	for _, h := range have {
		switch {
		case h.Name != f.Name:
		case h.File != f.File:
			return nil, false, fmt.Errorf("the Engine keeps %s with the roster %s, not %s, so nothing was handed to it: %s takes it back", f.Name, h.File, f.File, names.Expand(names.Tool+" {down} --apply"))
		case up && h.Env[roundsVar] != "":
			h.Env = maps.Clone(h.Env)
			delete(h.Env, roundsVar)
			return &h, true, nil
		default:
			return nil, false, nil
		}
	}
	return &f, false, nil
}

// workerEnv is the environment a worker for d's caller runs in, on call or
// kept: a hand-over's (launchdEnv), with what the caller has unset unset.
func workerEnv(d paths.Dirs) map[string]string {
	return engine.Unset(launchdEnv(d), slices.Concat(spec.EnvSettings, spec.Wired.Runtime("").Env.EnvSettings())...)
}

// keepIt hands f, whose Command the Engine took, to it for rounds; one it
// could not take is said as a warning, since its agents may run with no
// round.
func keepIt(ctx context.Context, fl *crew, f *spec.Fleet) {
	list, err := fleets(fl.Dirs)
	if err == nil {
		_, err = list.Hand(ctx, *f)
	}
	if err != nil {
		ui.Warn("%s was not handed to the Engine for rounds, so nothing wakes, stands down or starts its agents again: %v; %s hands it over", f.Name, err, names.Expand(names.Tool+" {up} --apply"))
	}
}

// handKept is hand, c handed for fl, which leaves fl kept by the Engine
// for rounds once the Engine took c: refused, with nothing applied, where
// the Engine keeps fl with another roster or its list can't be read. An
// Engine that is down is the hand's to answer (handUp starts it).
func handKept(ctx context.Context, door spec.EngineDoor, fl *crew, c spec.EngineCommand, actions int) (spec.EngineApplied, enginecmd.Handed, error) {
	up := c.Command == names.Up
	keep, anew, err := unkept(ctx, fl, up)
	if err != nil && !errors.Is(err, spec.ErrEngineDown) {
		return spec.EngineApplied{}, enginecmd.Untaken, err
	}
	switch {
	case keep != nil && up:
		con.Change("hand %s to the Engine  once this is applied, its worker makes the fleet's rounds, starting each declared agent as room frees", keep.Name)
	case keep != nil:
		con.Change("hand %s to the Engine  once this is applied, its worker makes the fleet's rounds and starts no other agent until %s", keep.Name, names.Expand(names.Tool+" {up} --apply"))
	}
	done, handed, err := hand(ctx, door, fl, c, actions)
	if keep != nil && (handed == enginecmd.Done || handed == enginecmd.NotAnswered) {
		keepAnew(ctx, fl, keep, anew)
	}
	return done, handed, err
}

// roundPlan is a round's plan for fl, planFor's, with no agent started
// afresh where the Engine keeps fl for a command other than up (roundsVar):
// a resume or a restart of an agent that ran stays.
func roundPlan(ctx context.Context, fl *crew) (plan.Plan, int) {
	p, code := planFor(ctx, fl)
	if code != 0 || keptFor() != roundsNamed {
		return p, code
	}
	p.Actions = slices.Clone(p.Actions)
	for i, a := range p.Actions {
		if a.Do == plan.Start {
			p.Actions[i].Do, p.Actions[i].Reason = plan.Leave, "not started: the Engine keeps "+fl.Roster.Project+" for the agents a command named, and "+names.Expand(names.Tool+" {up} --apply")+" starts the roster"
		}
	}
	return p, code
}
