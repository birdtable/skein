package cmd

// What engine start, stop and restart say of each fleet's agents: one count,
// from the read skein agent makes, and by name only the agents that did not
// come back. --json names every agent.

import (
	"context"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// fleetRuns is a fleet's agents by name, each in one of four: those that
// run, those that fell, those whose state is unread, and the rest. why is
// why none of them was read.
type fleetRuns struct {
	name                    string
	run, fell, unread, rest []string
	why                     string
}

// ranBefore is the agents that ran in each fleet before a restart, by the
// fleet's name; a fleet that was not read then has no entry.
type ranBefore map[string][]string

// fleetRunsOf is what runs in the fleet name, whose roster is at file, as read
// says it.
func fleetRunsOf(ctx context.Context, d paths.Dirs, name, file string, read func(context.Context, paths.Dirs, string) (StatusReport, int)) fleetRuns {
	r := fleetRuns{name: name}
	if rosterless(d, file) { //nolint:contextcheck // the registry bounds its own wait on the Engine
		r.why = "its skein.toml can't be read"
		return r
	}
	st, code := read(ctx, d, file)
	if code != 0 {
		r.why = "what runs there could not be read"
		return r
	}
	for _, a := range st.Agents {
		group, known := contract.GroupOf(contract.State(a.State))
		to := &r.rest
		switch {
		case !known:
			to = &r.unread
		case group == contract.GroupRunning:
			to = &r.run
		case group == contract.GroupDown:
			to = &r.fell
		}
		*to = append(*to, a.Name)
	}
	return r
}

// keptStatus is the Engine's own reading where it is young, else a live one.
func keptStatus(ctx context.Context, d paths.Dirs, file string) (StatusReport, int) {
	st, _, code := readStatusKept(ctx, d, file)
	return st, code
}

// ranIn is what runs in fleets now, for a restart to hold against what runs
// once the Engine is up again.
func ranIn(ctx context.Context, d paths.Dirs, fleets []spec.EngineFleet) ranBefore {
	ran := ranBefore{}
	for _, f := range fleets {
		if r := fleetRunsOf(ctx, d, f.Name, f.File, keptStatus); r.why == "" {
			ran[f.Name] = r.run
		}
	}
	return ran
}

// plan is r's line where the Engine is not up again: "acme: 2 agents run".
func (r fleetRuns) plan() string { return r.line("agent runs", "agents run", nil) }

// resumed is r's line once the Engine is up: how many run, and by name each
// that did not come back, one that ran before and does not now. Where what
// ran before was not read, or the Engine was down, that is one that fell.
func (r fleetRuns) resumed(before ranBefore) string {
	gone := r.fell
	if ran, read := before[r.name]; read {
		gone = slices.DeleteFunc(slices.Clone(ran), func(a string) bool {
			return slices.Contains(r.run, a) || slices.Contains(r.unread, a)
		})
	}
	return r.line("agent resumed", "agents resumed", gone)
}

// line is r's count of the agents that run, as one and many say it, of those
// it could not read, and gone's names. Under --json it names them all.
func (r fleetRuns) line(one, many string, gone []string) string {
	if r.why != "" {
		return r.name + ": its agents are unread: " + r.why
	}
	named := func(says string, agents []string) string {
		if !ui.Run.JSON || len(agents) == 0 {
			return says
		}
		return says + ": " + strings.Join(agents, ", ")
	}
	var parts []string
	switch n := len(r.run); {
	case n > 0:
		parts = append(parts, named(plural(n, one, many), r.run))
	case len(r.unread) == 0: // one unread may run, so none is not said (R5)
		parts = append(parts, "no agent runs")
	}
	if len(gone) > 0 {
		parts = append(parts, con.Attn("did not come back: "+strings.Join(gone, ", ")))
	}
	if n := len(r.unread); n > 0 {
		parts = append(parts, con.Attn(named(plural(n, "agent unread", "agents unread"), r.unread)))
	}
	if ui.Run.JSON {
		off := slices.DeleteFunc(slices.Concat(r.fell, r.rest), func(a string) bool { return slices.Contains(gone, a) })
		if len(off) > 0 {
			parts = append(parts, named("not running", off))
		}
	}
	return r.name + ": " + strings.Join(parts, "; ")
}
