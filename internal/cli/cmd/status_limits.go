package cmd

import (
	"cmp"
	"context"
	"os"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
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
// --autocompact. A config that can't be read leaves the line's. Each
// carries the share its warning is at and the window its rise is read over
// (context_warn and context_window), their defaults where none is set.
func contextLimits(d paths.Dirs, f *formation.Formation) map[string]statusread.ContextLimit {
	out := map[string]statusread.ContextLimit{}
	for _, a := range f.Agents {
		out[a.Name] = statusread.ContextLimit{Tokens: a.Context, WarnShare: config.DefaultContextWarn, Window: config.DefaultContextWindow}
	}
	mf, _ := machine.ConfigPath(d) //nolint:errcheck // no machine.toml is no machine level
	t, err := config.Load(config.Paths{Roster: f.Path(), Machine: mf, Dirs: d})
	if err != nil {
		return out
	}
	for _, a := range f.Agents {
		if e, err := t.Resolve(a.Name); err == nil {
			out[a.Name] = statusread.ContextLimit{Tokens: cmp.Or(e.Context, out[a.Name].Tokens), WarnShare: e.WarnShare(), Window: e.RiseWindow()}
		}
	}
	return out
}
