package statusread

// The starts the Host holds on this machine, read from skein-engine's socket
// for a fleet on its list: an agent that does not run and has a row is
// queued, for the row's reason. A start queued for the fleet's own limits
// has no row, and the ledger says it (observe.MarkQueued).

import (
	"context"
	"slices"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A HeldReading is the held starts the Engine answered, each agent's reason
// by name, or Unread, why it did not answer.
type HeldReading struct {
	Reasons map[string]string
	Unread  string
}

// ReadHeld asks the Engine whose state folder is state, through open, for
// project's starts held on this machine where ask is true, and waits
// EngineDeadline at most.
func ReadHeld(ctx context.Context, ask bool, open func(state string) spec.EngineHostQueue, state, project string) HeldReading {
	if !ask || open == nil {
		return HeldReading{}
	}
	queue := open(state)
	rows, err := inTime(ctx, func(ctx context.Context) ([]spec.HostQueued, error) {
		return queue.HeldStarts(ctx, project, agentrows.Machine())
	})
	if err != nil {
		return HeldReading{Unread: "skein-engine did not answer its held starts: " + err.Error()}
	}
	out := HeldReading{Reasons: map[string]string{}}
	for _, r := range rows {
		out.Reasons[r.Agent] = r.Reason
	}
	return out
}

// Mark says queued of agent where it has a held start and does not run: a
// live session, a person's stop and an unread state are left as they are,
// but an unknown one whose process is gone (observed.Answer.Gone).
func (h HeldReading) Mark(agent string, gone bool, state, why, note *string) {
	reason, held := h.Reasons[agent]
	if !held {
		return
	}
	down := []contract.State{contract.StoppedUnexpectedly, contract.Exited, contract.NotStarted, contract.Queued}
	if slices.Contains(down, contract.State(*state)) || gone && contract.State(*state) == contract.Unknown {
		*state, *why, *note = string(contract.Queued), observe.StatusWhy(reason), ""
	}
}

// Said is what status says it could not read of the Engine, the agents' rows
// first and then the held starts.
func (e EngineReading) Said(h HeldReading) []string {
	var out []string
	for _, unread := range []string{e.Unread, h.Unread} {
		if unread != "" {
			out = append(out, unread+"; states are read from hooks, the list and the records as before")
		}
	}
	return out
}
