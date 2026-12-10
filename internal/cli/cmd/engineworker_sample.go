package cmd

import (
	"context"
	"sort"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// sampleAfter records, after a round of the Engine's worker, what each
// running agent's process tree holds, one sample event each
// engine.SampleEvery, for the morning report's RAM per role. A tree that
// could not be read is said, and the next sample tries again (R9).
func sampleAfter(ctx context.Context) func(c *crew) {
	var told ui.Told
	var s *engine.Sampler
	return func(c *crew) {
		if s == nil {
			state, project := c.Dirs.State, c.Roster.Project
			s = &engine.Sampler{Project: project, Now: c.Now,
				Tree: func(root int) ([]int, error) {
					tree, err := proc.Reader{}.Tree(root)
					pids := make([]int, 0, len(tree))
					for _, p := range tree {
						pids = append(pids, p.PID)
					}
					return pids, err
				},
				Footprint: proc.Footprint,
				Put: func(ctx context.Context, e spec.SpoolEvent) error {
					return spec.SpoolAppend(ctx, state, engineEvents(state), e)
				}}
		}
		var running []engine.Running
		for name, o := range c.World.Observed {
			if !o.Dead && o.State.Running() && o.OwnPID > 0 {
				running = append(running, engine.Running{Agent: name, PID: o.OwnPID})
			}
		}
		sort.Slice(running, func(i, j int) bool { return running[i].Agent < running[j].Agent })
		told.Tell(con.Info, s.Round(ctx, running),
			"the agents' memory was not sampled for some, and the next sample tries again: %s", "the agents' memory is sampled again")
	}
}
