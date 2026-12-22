package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// ProcessEnds is the system's notice of a process's end, until ctx ends,
// set by the binary; nil gives none, as in a test that sets none.
var ProcessEnds func(ctx context.Context) (spec.ExitWatch, error) //nolint:gochecknoglobals // the binary's wiring, as EngineStream

// processEnds is the watch's trigger on its agents' processes ending, nil
// where this system gives no notice of one, said once: an agent that
// crashes is then found by the safety round, as one whose binding names no
// process is anywhere.
func processEnds(ctx context.Context, warn func(string, ...any)) *plan.Ends {
	if ProcessEnds == nil {
		return nil
	}
	w, err := ProcessEnds(ctx)
	if err != nil {
		crashUnseen(warn)(err)
		return nil
	}
	return plan.NewEnds(w, crashUnseen(warn))
}

// crashUnseen says by warn what a person loses with no notice of a process's
// end, and why there is none.
func crashUnseen(warn func(string, ...any)) func(error) {
	return func(err error) {
		warn("an agent that crashes is found at the safety round, not at once: %v", err)
	}
}

// watchEnds hands ends the process of each agent the round read as running.
// One that can't be watched is left to the hook's session end and the
// safety round, and tried again by the agent's next round.
func (fl *crew) watchEnds(ctx context.Context, ends *plan.Ends) {
	if ends == nil {
		return
	}
	for name, o := range fl.World.Observed {
		if o.Dead || o.OwnPID <= 0 || o.OwnStart == "" || !fl.readNow(name) || !o.Held && !o.State.Running() {
			continue
		}
		_ = ends.Watch(ctx, name, o.OwnPID, o.OwnStart) //nolint:errcheck // as above: the safety round reads it
	}
}
