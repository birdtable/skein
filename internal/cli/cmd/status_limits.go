package cmd

import (
	"context"
	"os"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
)

// guardsOff is a warning for each agent of the roster at file whose
// adopted session runs outside skein, without its guards. It says
// nothing of a roster that does not load or a list that can't be read:
// placeRoster and the homes say those.
func (sr statusRead) guardsOff(ctx context.Context, file string) []string {
	if _, err := os.Stat(file); file == "" || err != nil {
		return nil
	}
	mp, err := machine.ConfigPath(sr.dirs)
	if err != nil {
		return nil
	}
	t, err := config.Load(config.Paths{Roster: file, Machine: mp, Dirs: sr.dirs})
	if err != nil {
		return nil
	}
	_, homes, _, err := machineHomes(sr.dirs)
	if err != nil {
		return nil
	}
	var warn []string
	for _, a := range sr.report(t.Formation, sessions(ctx, homes).Reads).Agents {
		if a.Adopted {
			warn = append(warn, a.Name+": "+plan.GuardsOff+": no ask guard and no push gate, since skein's hooks come in on a session's command line and can't be added to one that runs; "+plan.GuardsOn+" (G-115)")
		}
	}
	return warn
}

// adoptedOutside is whether one of cands, agent's, has a binding that is
// adopt's and names the session rd, which runs: a session skein starts has
// its binding rewritten by its SessionStart hook, so one still bound by
// adopt has not started through skein since.
func adoptedOutside(cands []state.Candidate, agent string, rd spec.SessionRead, d state.Derived) bool {
	for _, c := range cands {
		if b := c.Binding; c.Agent == agent && b != nil && b.Source == SourceAdopt && b.SessionID != "" && b.SessionID == rd.Record.SessionID && d.State.Running() {
			return true
		}
	}
	return false
}

// stopHolds is which agents a person's stop holds down (stopped.json),
// each held by you; none when the file can't be read, which then
// says nothing of an agent's state.
func stopHolds(d paths.Dirs, project string) map[string]bool {
	out := map[string]bool{}
	path, err := stoppedFile(d, project)
	if err != nil {
		return out
	}
	holds, _ := plan.ReadStopped(path)
	for a, h := range holds {
		out[a] = !plan.Wakes(h.Reason) // asleep or parked is not a person's hold
	}
	return out
}

// contextLimits is each agent's context with every level applied, machine to agent:
// an agent's own line sets it rarely, its kind file usually, so reading
// the line alone left status without the limit the start passes as
// --autocompact. A config that can't be read leaves the line's.
func contextLimits(d paths.Dirs, f *formation.Formation) map[string]int {
	out := map[string]int{}
	for _, a := range f.Agents {
		out[a.Name] = a.Context
	}
	mf, _ := machine.ConfigPath(d) //nolint:errcheck // no machine.toml is no machine level
	t, err := config.Load(config.Paths{Roster: f.Path(), Machine: mf, Dirs: d})
	if err != nil {
		return out
	}
	for _, a := range f.Agents {
		if e, err := t.Resolve(a.Name); err == nil && e.Context > 0 {
			out[a.Name] = e.Context
		}
	}
	return out
}
