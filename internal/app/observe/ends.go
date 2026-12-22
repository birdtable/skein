package observe

// The resume detector: what the plan's resume-or-fresh rule reads of each
// agent's last run.

import "github.com/birdtable/skein/internal/plan"

// EndLog is what Ends reads of the ledger.
type EndLog interface {
	RunLog
	Ending(agent string) (asked, finished bool)
}

// Endings are the reads Ends makes. Context is the context agent's session
// had at its last reply, false where it was not read; the plan calls it only
// for an agent about to resume.
type Endings struct {
	Log     func() (EndLog, error)
	Cleared func(agent string) bool
	Context func(agent string) (int64, bool)
}

// Ends puts on each agent whether skein asked it to stand down, which is
// from the log, and whether a clear changed its session, and gives the plan
// its context read. A log that can't be read says nothing of how a run
// ended (R5).
func Ends(w *plan.World, r Endings) {
	log, err := r.Log()
	for name, o := range w.Observed {
		if err == nil {
			asked, finished := log.Ending(name)
			switch {
			case asked:
				o.Ended = plan.EndedAsked
			case finished, o.Dead && o.Exit != nil && *o.Exit == 0:
				o.Ended = plan.EndedOwn
			}
			o.Unended = log.Runs(name).Unended
		}
		o.Cleared = r.Cleared(name)
		w.Observed[name] = o
	}
	w.Context = r.Context
}
