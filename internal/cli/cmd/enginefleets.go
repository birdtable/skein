package cmd

// Each fleet's count line for skein engine and the app's Engine page: the
// agents status reads, counted by contract.Tally.

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/observe"
	guardcontract "github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/registry"
)

// countFleet counts the agents of the registered project name; a test sets it.
var countFleet = tallyFleet //nolint:gochecknoglobals // a seam the tests set

// countFleets counts each of got's fleets.
func countFleets(ctx context.Context, d paths.Dirs, got *engine.Looked) {
	got.Count(func(name string) (contract.Count, error) { return countFleet(ctx, d, name) })
}

// tallyFleet is the count of name's agents, from the Engine's reading where
// it is whole and young, else read live (readStatusKept).
func tallyFleet(ctx context.Context, d paths.Dirs, name string) (contract.Count, error) {
	projects, err := registry.Registered(d) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if err != nil {
		return contract.Count{}, fmt.Errorf("the projects on this machine could not be read: %w", err)
	}
	for _, p := range projects {
		if p.Name != name {
			continue
		}
		if p.Status != registry.OK {
			return contract.Count{}, errors.New("its file does not open: " + p.File)
		}
		st, _, code := readStatusKept(ctx, d, p.File)
		if code != 0 {
			return contract.Count{}, errors.New("its agents could not be read")
		}
		return contract.Tally(seenOf(d, name, st.Agents), false), nil
	}
	return contract.Count{}, errors.New("no project of that name is registered on this machine")
}

// seenOf is agents as contract.Tally counts them, a queued one with the
// guard that holds its start, left out where the ledger is unread.
func seenOf(d paths.Dirs, project string, agents []AgentStatus) []contract.Seen {
	holding, err := observe.Holds(d, project)
	out := make([]contract.Seen, 0, len(agents))
	for _, a := range agents {
		s := contract.Seen{State: contract.State(a.State), WaitingFor: a.Note}
		if s.State == contract.Queued && err == nil {
			if reason, ok := holding(a.Name); ok {
				s.HeldBy = guardcontract.HoldGuard(reason)
			}
		}
		out = append(out, s)
	}
	return out
}
