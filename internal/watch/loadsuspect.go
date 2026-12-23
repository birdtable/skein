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

// LoadSuspectFindings are one finding for each agent whose kept runs marked
// load_suspect ended within LoadSuspectWindow of now and not before from,
// when the fleet's loop began (zero for a round of no loop): told to the
// agent and to its lead, the operator where that is its lead, with how many
// runs and their span, and dated by the latest one's end. A run whose agent
// the roster (agent) does not name is told to no one. Reads only: nothing is
// rerun.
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
		detail := redRun(g.last)
		if g.n > 1 {
			detail = fmt.Sprintf("%d red runs from %s to %s, the latest %s", g.n, minute(g.first), minute(*g.last.EndedAt), detail)
		}
		out = append(out, Finding{
			Agent: name, Kind: LoadSuspect, Since: *g.last.EndedAt, Lead: lead, Operator: lead == "",
			Detail: detail + ": the machine was loaded, rerun alone before you diagnose",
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
