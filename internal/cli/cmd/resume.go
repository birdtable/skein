package cmd

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/view/read"
)

// observeEnds puts on each agent what the resume-or-fresh rule reads of its
// last run: whether skein asked it to stand down, which is
// from runs.jsonl, and whether a /clear changed its session, which is the
// binding's last SessionStart. A ledger that can't be read says nothing of
// how it ended, so it resumes (R5).
func (fl *crew) observeEnds(ctx context.Context, w *plan.World) {
	lines, _, err := ledger.Read(fl.Dirs, fl.Roster.Project)
	fl.MarkTickets(ctx, w, heldTickets(lines, err))
	for name, o := range w.Observed {
		if err == nil {
			asked, finished := ledger.Ending(lines, name)
			switch {
			case asked:
				o.Ended = plan.EndedAsked
			case finished, o.Dead && o.Exit != nil && *o.Exit == 0:
				o.Ended = plan.EndedOwn
			}
		}
		o.Cleared = observe.Cleared(fl.Dirs, fl.Roster.Project, name)
		w.Observed[name] = o
	}
	w.Context = fl.lastContext
}

// lastContext is the context agent's session had at its last reply, from
// the transcripts the view reads, asked only of an agent about to resume.
func (fl *crew) lastContext(agent string) (int64, bool) {
	dirs := make([]string, 0, len(fl.Homes))
	for _, h := range fl.Homes {
		dirs = append(dirs, h.Dir)
	}
	cands, _ := candidates(fl.Dirs, fl.Roster)
	session := fl.World.Observed[agent].Session
	for _, c := range cands {
		if c.Agent == agent && c.Dir != "" {
			if used := read.ContextNow(dirs, c.Dir, c.Binding, session, othersSessions(&fl.report, cands, agent), time.Now()); used != nil {
				return int64(*used), true
			}
		}
	}
	return 0, false
}
