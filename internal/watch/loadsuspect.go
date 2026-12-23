package watch

import (
	"fmt"
	"time"

	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// LoadSuspect is the kind of a finding that a run an agent made ended red
// while the machine's load was above its cores.
const LoadSuspect = "red run under load"

// LoadSuspectWindow is how far back a kept run is still told: an older one
// is never told, so a round that reads no history tells none.
const LoadSuspectWindow = 2 * time.Hour

// LoadSuspectFindings are the kept runs that ended within LoadSuspectWindow
// of now marked load_suspect, as findings: each told to the agent that made
// the run and to its lead, the operator where that is its lead, and dated by
// when the run ended, so a run is one episode. A run whose agent the roster
// (agent) does not name is told to no one. Reads only: nothing is rerun.
func LoadSuspectFindings(runs []spec.JobRun, agent func(name string) (formation.Agent, bool), now time.Time) []Finding {
	var out []Finding
	for _, r := range runs {
		if !r.LoadSuspect || r.EndedAt == nil || r.Exit == nil || now.Sub(*r.EndedAt) >= LoadSuspectWindow {
			continue
		}
		a, ok := agent(r.Agent)
		if !ok {
			continue
		}
		lead := a.Parent()
		if lead == formation.Operator {
			lead = ""
		}
		load := "?"
		if r.LoadMean != nil {
			load = fmt.Sprintf("%.0f", *r.LoadMean)
		}
		out = append(out, Finding{
			Agent: a.Name, Kind: LoadSuspect, Since: *r.EndedAt, Lead: lead, Operator: lead == "",
			Detail: fmt.Sprintf("%s exit %d at mean load %s: the machine was loaded, rerun alone before you diagnose", r.Job, *r.Exit, load),
		})
	}
	return out
}
