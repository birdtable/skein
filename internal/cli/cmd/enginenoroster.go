package cmd

// What engine stop counts of a fleet whose skein.toml can't be read: what
// runs is taken from the Engine's own rows and the launchers' sessions, so
// one bad file does not keep a person from stopping the Engine.

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A blindFleet is a fleet with no readable roster that has agents that may
// run: those found, or untold, why they could not be found.
type blindFleet struct {
	name    string
	running []string
	untold  string
}

// rosterless is whether the roster at file does not load.
func rosterless(d paths.Dirs, file string) bool {
	_, _, err := treeOr(d, file, rostertree.LoadKept)
	return err != nil
}

// readBlind is what runs in f without its roster. owned is whether the
// Engine keeps f: only then is a row that can't be read a failure, since it
// keeps none of another fleet. The launchers asked are tmux and each one a
// row names.
func readBlind(ctx context.Context, d paths.Dirs, f spec.EngineFleet, owned bool) blindFleet {
	b := blindFleet{name: f.Name}
	found, launchers := map[string]bool{}, map[string]bool{"tmux": true}
	if EngineReads != nil {
		rows, err := EngineReads(d.State).AgentStates(ctx, f.Name)
		if err != nil && owned {
			b.untold = "the Engine's rows of it could not be read: " + err.Error()
			return b
		}
		for _, r := range rows {
			if r.Launcher != "" {
				launchers[r.Launcher] = true
			}
			if r.State == spec.AgentRunning {
				found[r.Agent] = true
			}
		}
	}
	for _, n := range slices.Sorted(maps.Keys(launchers)) {
		l, err := launcherFor(n, spec.LauncherOptions{Records: d.State})
		var held []spec.Handle
		if err == nil {
			held, err = l.List(ctx, f.Name)
		}
		if err != nil {
			b.untold = "the sessions of " + n + " could not be read: " + err.Error()
			return b
		}
		for _, h := range held {
			found[h.Agent] = true
		}
	}
	b.running = slices.Sorted(maps.Keys(found))
	return b
}

// checkLine is the command that says what is wrong in a fleet's files.
func checkLine(fleet string) string {
	return names.Expand(names.Tool + " " + names.Check + " --fleet " + fleet)
}

// blindWords is each of blind as a refusal says it.
func blindWords(blind []blindFleet) string {
	var parts []string
	for _, b := range blind {
		says := b.name + "'s skein.toml can't be read, "
		if b.untold != "" {
			says += "and what runs there can't be told: " + b.untold
		} else {
			says += "and agents run there: " + strings.Join(b.running, ", ")
		}
		parts = append(parts, says+". "+checkLine(b.name)+" says what to mend")
	}
	return strings.Join(parts, "; ")
}

// leftOpenBlind is what a stop leaves open of blind, "" for none.
func leftOpenBlind(blind []blindFleet) string {
	var parts []string
	for _, b := range blind {
		parts = append(parts, b.name+"'s agents")
	}
	return strings.Join(parts, " and ")
}
