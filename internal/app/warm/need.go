package warm

import (
	"fmt"
	"time"
)

// Need is the brief's setup line for the worktree at root: that the step
// is running, started beside the session; or that it is due and skein warm
// runs it; and "" while it is neither or a reading fails.
func Need(s Seat, root string, step Step) string {
	file, err := s.record()
	if err != nil {
		return ""
	}
	p, err := Decide(root, s.Repo, file, step, false)
	switch {
	case err != nil || p.What == Current:
		return ""
	case !p.Since.IsZero():
		return fmt.Sprintf("the repo's setup step (%s) is running in this worktree since %s, under skein job %s; skein warm says when it has ended. Wait for it before your first gate", p.Step.Run[0], p.Since.Format(time.RFC3339), step.Job)
	}
	return fmt.Sprintf("the repo's setup step is due. Before your first gate, run skein warm --apply: it will %s", p.Line())
}
