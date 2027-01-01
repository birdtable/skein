package statusread

// The starts the Host holds on this machine, read from skein-engine's socket
// for a fleet on its list: an agent that does not run and has a row is
// queued, for the row's reason. A start queued for the fleet's own limits
// has no row, and the ledger says it (observe.MarkQueued).

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/observe"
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
	rows, err := inTime(ctx, func(ctx context.Context) ([]spec.HostQueued, error) {
		return open(state).HeldStarts(ctx, project, agentrows.Machine())
	})
	if err != nil {
		return HeldReading{Unread: spec.EngineTitle + " did not answer its held starts: " + err.Error()}
	}
	out := HeldReading{Reasons: map[string]string{}}
	for _, r := range rows {
		out.Reasons[r.Agent] = r.Reason
	}
	return out
}

// HeldStarts are project's starts held on this machine, as the Engine whose
// state folder is state answers through open: none where the fleet is not on
// the Engine's list, which list gives, since it is then not asked. Each of
// the two is waited for EngineDeadline at most.
func HeldStarts(ctx context.Context, list func(state string) spec.FleetList, open func(state string) spec.EngineHostQueue, state, project string) ([]spec.HostQueued, error) {
	if open == nil {
		return nil, nil
	}
	handed, err := inTime(ctx, func(ctx context.Context) (bool, error) { return OnList(ctx, list, state, project) })
	if err != nil {
		return nil, fmt.Errorf("the Engine's list of fleets: %w", err)
	}
	if !handed {
		return nil, nil
	}
	return inTime(ctx, func(ctx context.Context) ([]spec.HostQueued, error) {
		return open(state).HeldStarts(ctx, project, agentrows.Machine())
	})
}

// Mark says queued of agent where it has a held start and does not run, by
// observe.ByHold's rule: its state is the one its pane was read for.
func (h HeldReading) Mark(agent string, gone bool, state, why, note *string) {
	observe.MarkHold(gone, state, why, note, func() (string, bool) {
		reason, held := h.Reasons[agent]
		return reason, held
	})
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
