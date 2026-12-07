package cmd

import (
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/view/read"
)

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

func (r reading) Cleared(agent string) bool {
	return observe.Cleared(r.fl.Dirs, r.fl.Roster.Project, agent)
}

func (r reading) LastContext(agent string) (int64, bool) { return r.fl.lastContext(agent) }

func (l logLines) Ending(agent string) (bool, bool) { return ledger.Ending(l.lines, agent) }
