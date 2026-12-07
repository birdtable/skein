package loop

import (
	"github.com/birdtable/skein/internal/plan"
)

// Changes puts on p the keys of each running agent's config that changed
// since its start, and is the warnings for those it could not read.
func (fl *Crew) Changes(p *plan.Plan) []string {
	var unread []string
	p.Changes, unread = plan.ConfigChanges(fl.World, fl.Dirs)
	return unread
}
