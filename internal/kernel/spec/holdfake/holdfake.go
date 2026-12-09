// Package holdfake is a fleet's stop holds in memory, for tests.
package holdfake

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Holds is spec.HoldRows in memory, safe for goroutines. Its zero value
// holds nothing; a hold missing what the store would refuse it for is
// spec.ErrRefusedRow, as the store's.
type Holds struct {
	mu    sync.Mutex
	holds map[[2]string]spec.StopHold
}

var _ spec.HoldRows = (*Holds)(nil)

var (
	statesMu sync.Mutex            //nolint:gochecknoglobals // the fakes by state folder: the registry's function takes no value to hold them
	states   = map[string]*Holds{} //nolint:gochecknoglobals // as statesMu
)

// of is the holds of state, made on its first use.
func of(state string) *Holds {
	statesMu.Lock()
	defer statesMu.Unlock()
	if states[state] == nil {
		states[state] = &Holds{}
	}
	return states[state]
}

// At is the holds of the Engine of state: one fake for a state folder, so
// tests with folders of their own never meet.
func At(state string) spec.HoldRows { return of(state) }

// Wire registers At as the build's holds, which it stays for the test
// binary, and returns the holds of state, to seed and to read.
func Wire(t testing.TB, state string) *Holds {
	t.Helper()
	spec.RegisterHolds(At)
	return of(state)
}

// Holds is every hold of project, sorted by agent.
func (f *Holds) Holds(_ context.Context, project string) ([]spec.StopHold, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []spec.StopHold
	for k, h := range f.holds {
		if k[0] == project {
			out = append(out, h)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Agent < out[j].Agent })
	return out, nil
}

// PutHolds keeps each of holds in place of its agent's, an agent a person's
// stop holds left as it is unless overStops.
func (f *Holds) PutHolds(_ context.Context, holds []spec.StopHold, overStops bool) error {
	for _, h := range holds {
		if h.Project == "" || h.Agent == "" || h.By == "" || h.At.IsZero() {
			return fmt.Errorf("%w: a hold names its fleet, agent, holder and time: %+v", spec.ErrRefusedRow, h)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.holds == nil {
		f.holds = map[[2]string]spec.StopHold{}
	}
	for _, h := range holds {
		k := [2]string{h.Project, h.Agent}
		if old, ok := f.holds[k]; ok && old.Reason == "" && !overStops {
			continue
		}
		h.At = h.At.UTC()
		f.holds[k] = h
	}
	return nil
}

// ReleaseHolds takes out the holds scope picks, and returns the agents they
// held, sorted.
func (f *Holds) ReleaseHolds(_ context.Context, project string, agents []string, scope string) ([]string, error) {
	switch scope {
	case spec.ReleasePersons, spec.ReleaseNamed, spec.ReleaseWaking:
	default:
		return nil, fmt.Errorf("%w: a release has the scope named, persons or waking, not %q", spec.ErrRefusedRow, scope)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for k, h := range f.holds {
		if k[0] != project {
			continue
		}
		switch {
		case scope == spec.ReleasePersons && h.Reason != "":
			continue
		case scope != spec.ReleasePersons && !slices.Contains(agents, h.Agent):
			continue
		case scope == spec.ReleaseWaking && h.Reason == "":
			continue
		}
		delete(f.holds, k)
		out = append(out, h.Agent)
	}
	sort.Strings(out)
	return out, nil
}
