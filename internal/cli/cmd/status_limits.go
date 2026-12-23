package cmd

import (
	"context"
	"os"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
)

// sessionWarnings is a warning for each agent of the roster at file whose
// adopted session runs outside skein, without its guards, and for each
// running one a switch of account left with no Remote Control link or the
// short name (plan.LinkNote). It says
// nothing of a roster that does not load or a list that can't be read:
// placeRoster and the homes say those.
func (sr statusRead) sessionWarnings(ctx context.Context, file string) []string {
	if _, err := os.Stat(file); file == "" || err != nil {
		return nil
	}
	mp, err := machine.ConfigPath(sr.dirs)
	if err != nil {
		return nil
	}
	t, err := rostertree.LoadKept(rostertree.Paths{Roster: file, Machine: mp, Dirs: sr.dirs})
	if err != nil {
		return nil
	}
	_, homes, _, err := machineHomesIn(ctx, sr.dirs)
	if err != nil {
		return nil
	}
	loop.SeedFromKept(ctx, sr.dirs, t.Formation.Project)
	var warn []string
	for _, a := range sr.report(ctx, t.Formation, sessions(ctx, homes).Reads).Agents {
		if a.Adopted {
			warn = append(warn, a.Name+": "+plan.GuardsOff+": no ask guard and no push gate, since skein's hooks come in on a session's command line and can't be added to one that runs; "+plan.GuardsOn+"")
		}
		if a.link != "" {
			warn = append(warn, a.Name+": "+a.link)
		}
	}
	return warn
}

// stopHolds is which agents a person's stop holds down (the holds table),
// each held by you; none when the file can't be read, which then
// says nothing of an agent's state.
func stopHolds(ctx context.Context, d paths.Dirs, project string) map[string]bool {
	out := map[string]bool{}
	holds, _ := holdsOf(d, project).ReadStoppedIn(ctx) //nolint:errcheck // holds that can't be read say nothing of a state
	for a, h := range holds {
		out[a] = !plan.Wakes(h.Reason) // asleep or parked is not a person's hold
	}
	return out
}

// contextLimits is each agent's context, model and effort with every level applied, machine to agent:
// an agent's own line sets it rarely, its kind file usually, so reading
// the line alone left status without the limit the start passes as
// --autocompact, and context_warn and context_window. A config that can't be read leaves the line's.
func contextLimits(d paths.Dirs, f *formation.Formation) map[string]statusread.ContextLimit {
	out := map[string]statusread.ContextLimit{}
	mf, _ := machine.ConfigPath(d) //nolint:errcheck // no machine.toml is no machine level
	t, err := rostertree.LoadKept(rostertree.Paths{Roster: f.Path(), Machine: mf, Dirs: d})
	for _, a := range f.Agents {
		out[a.Name] = statusread.ContextLimit{Tokens: a.Context}
		if err != nil {
			continue
		}
		if e, err := t.Resolve(a.Name); err == nil {
			out[a.Name] = statusread.ContextLimit{Tokens: e.Context, WarnShare: e.WarnShare(), Window: e.RiseWindow(), Model: e.Model, Effort: e.Effort}
		}
	}
	return out
}
