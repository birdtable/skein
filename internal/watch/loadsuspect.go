package watch

import (
	"fmt"
	"slices"
	"strings"
	"time"

	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// LoadSuspect is the kind of a finding that a run an agent made ended red
// while the machine's load was above its cores.
const LoadSuspect = "red run under load"

// LoadSuspectWindow is how long after its end a kept run is still told: an
// older one stays in the job history alone.
const LoadSuspectWindow = 15 * time.Minute

// redLoaded ends a red run under load's detail: what to do about it.
const redLoaded = ": the machine was loaded, rerun alone before you diagnose"

// redRuns are the runs one finding counts: how many, the first one's end and
// the latest as redRun says it. Its latest end is the finding's Since.
type redRuns struct {
	n      int
	first  time.Time
	latest string
}

// oneRedRunNote is findings with the red runs under load of one lead's
// agents, or of the operator's, as one finding, so a round tells a lead one
// note however many of its reports had one: the latest agent's, counting all.
func oneRedRunNote(findings []Finding) []Finding {
	type group struct {
		at, agents int
		redRuns
	}
	by := map[string]*group{}
	var out []Finding
	for _, f := range findings {
		if f.Kind != LoadSuspect {
			out = append(out, f)
			continue
		}
		g := by[f.Lead]
		if g == nil {
			by[f.Lead] = &group{at: len(out), agents: 1, redRuns: f.red}
			out = append(out, f)
			continue
		}
		g.agents++
		g.n += f.red.n
		if f.red.first.Before(g.first) {
			g.first = f.red.first
		}
		if f.Since.After(out[g.at].Since) {
			out[g.at], g.latest = f, f.red.latest
		}
	}
	for _, g := range by {
		if g.agents > 1 {
			f := &out[g.at]
			f.Detail = fmt.Sprintf("the latest of %d red runs by %d agents from %s to %s: %s%s", g.n, g.agents, minute(g.first), minute(f.Since), g.latest, redLoaded)
		}
	}
	return out
}

// LoadSuspectFindings are one finding for each agent whose kept runs marked
// load_suspect ended within LoadSuspectWindow of now and not before from,
// when the fleet's loop began (zero for a round of no loop): told to the
// agent's lead, the operator where that is its lead, and not to the agent,
// which saw its own run end. It says how many runs and their span, and is
// dated by the latest one's end. A run whose agent the roster (agent) does not
// name is told to no one. Reads only: nothing is rerun.
func LoadSuspectFindings(runs []spec.JobRun, agent func(name string) (formation.Agent, bool), from, now time.Time) []Finding {
	type red struct {
		a     formation.Agent
		last  spec.JobRun
		first time.Time
		n     int
	}
	by := map[string]*red{}
	var names []string
	for _, r := range runs {
		if !r.LoadSuspect || r.EndedAt == nil || r.Exit == nil || r.EndedAt.Before(from) || now.Sub(*r.EndedAt) >= LoadSuspectWindow {
			continue
		}
		a, ok := agent(r.Agent)
		if !ok {
			continue
		}
		g := by[a.Name]
		if g == nil {
			g = &red{a: a, last: r, first: *r.EndedAt}
			by[a.Name], names = g, append(names, a.Name)
		}
		g.n++
		if r.EndedAt.Before(g.first) {
			g.first = *r.EndedAt
		}
		if r.EndedAt.After(*g.last.EndedAt) {
			g.last = r
		}
	}
	slices.Sort(names)
	var out []Finding
	for _, name := range names {
		g := by[name]
		lead := g.a.Parent()
		if lead == formation.Operator {
			lead = ""
		}
		latest := redRun(g.last)
		detail := latest
		if g.n > 1 {
			detail = fmt.Sprintf("%d red runs from %s to %s, the latest %s", g.n, minute(g.first), minute(*g.last.EndedAt), detail)
		}
		out = append(out, Finding{
			Agent: name, Kind: LoadSuspect, Since: *g.last.EndedAt, Lead: lead, Operator: lead == "",
			Detail: detail + redLoaded,
			red:    redRuns{g.n, g.first, latest},
		})
	}
	return out
}

// redRun is what r was and how it ended: its job, its command cut short and
// the tree it ran on where the history knows them, its exit and its load.
func redRun(r spec.JobRun) string {
	var what []string
	if c := []rune(r.Command); len(c) > 80 {
		what = append(what, string(c[:80])+"...")
	} else if len(c) > 0 {
		what = append(what, r.Command)
	}
	if r.Tree != "" {
		what = append(what, "tree "+r.Tree[:min(7, len(r.Tree))])
	}
	name := r.Job
	if len(what) > 0 {
		name += " (" + strings.Join(what, ", ") + ")"
	}
	load := "?"
	if r.LoadMean != nil {
		load = fmt.Sprintf("%.0f", *r.LoadMean)
	}
	return fmt.Sprintf("%s exit %d at mean load %s", name, *r.Exit, load)
}

func minute(t time.Time) string { return t.UTC().Format("15:04Z") }
