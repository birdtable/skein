package guard

import (
	"context"

	"github.com/birdtable/skein/internal/domain/guard/contract"
)

// Setup is the check after the holder: an agent whose worktree's last run
// of its repo's setup step failed is held, since that start already ran on
// the worktree, until a person runs the step again (skein warm --apply)
// and it ends 0. Failed reads the agent's record: why its last run failed,
// "" where it did not or there is none. A record that can't be read
// refuses the start, as every check does.
type Setup struct {
	Failed func(project, agent string) (string, error)
}

// Name is "setup".
func (Setup) Name() string { return NameSetup }

// Check is the guard's answer for s.
func (g Setup) Check(_ context.Context, s contract.Start) contract.Verdict {
	if g.Failed == nil {
		return contract.Verdict{Reason: "no setup step is read"}
	}
	why, err := g.Failed(s.Project, s.Agent)
	switch {
	case err != nil:
		return unreadV("%s's setup record: %v", s.Agent, err)
	case why != "":
		return refusedV("setup failed: %s", why)
	}
	return contract.Verdict{Reason: "no failed setup step"}
}
