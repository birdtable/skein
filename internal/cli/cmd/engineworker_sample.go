package cmd

import (
	"context"
	"sort"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// ProcFootprint is a process's memory by the figure the system sums, wired
// by the program from its adapter.
var ProcFootprint func(pid int) (int64, error) //nolint:gochecknoglobals // a slot the program fills, as Root is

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
			procs, err := spec.WiredProcesses()
			if err != nil {
				told.Tell(con.Info, err, "the agents' memory was not sampled: %s", "the agents' memory is sampled again")
				return
			}
			s = engine.NewSampler(project, c.Now, procs, ProcFootprint, func(ctx context.Context, e spec.SpoolEvent) error {
				return spec.SpoolAppend(ctx, state, engineEvents(state), e)
			})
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

// sampling is hold, then sample, for one round's end.
func sampling(hold func(*crew, plan.Plan), sample func(*crew)) func(*crew, plan.Plan) {
	return func(c *crew, p plan.Plan) {
		hold(c, p)
		sample(c)
	}
}
