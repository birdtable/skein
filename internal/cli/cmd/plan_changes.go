package cmd

import (
	"github.com/birdtable/skein/internal/plan"
)

// changes puts on p the keys of each running agent's config that changed
// since its start (#1766), and is the warnings for those it could not read.
func (fl *crew) changes(p *plan.Plan) []string {
	var unread []string
	p.Changes, unread = plan.ConfigChanges(fl.World, fl.Dirs)
	return unread
}

// printChanges prints p's changed keys, each when told says it is new, and
// returns now: a change takes nothing until the agent starts again, so it
// is said in the plan's words, not done.
func printChanges(p plan.Plan, told func(string) bool, now map[string]bool) map[string]bool {
	for _, c := range p.Changes {
		if line := c.Line(); told("changed: " + line) {
			con.Info("%s", con.Attn(line))
		}
	}
	return now
}
