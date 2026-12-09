package loop

import (
	"context"

	"github.com/birdtable/skein/internal/plan"
)

// Changes puts on p the keys of each running agent's config that changed
// since its start, and is the warnings for those it could not read.
func (c *Crew) Changes(ctx context.Context, p *plan.Plan) []string {
	var unread []string
	p.Changes, unread = plan.ConfigChanges(ctx, c.World, c.Dirs)
	return unread
}
