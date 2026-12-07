package loop

// What a read of what runs asks its launcher, side by side, and what
// it counts of the answers.

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// statesAtOnce is how many sessions a read asks its launcher about at once.
// A launcher may answer one workspace a call, about 1.7 s each on a loaded Mac,
// so a fleet's sessions asked in turn took 14 s of every send and park.
const statesAtOnce = 8

// HeldState is what the launcher said of one session it holds.
type HeldState struct {
	Hold spec.Holding
	Err  error
}

// States is the launcher's word on each of held, in held's order, asked
// statesAtOnce at a time.
func (fl *Crew) States(ctx context.Context, held []spec.Handle) []HeldState {
	out := make([]HeldState, len(held))
	room := make(chan struct{}, statesAtOnce)
	var wg sync.WaitGroup
	for i, h := range held {
		room <- struct{}{}
		wg.Go(func() {
			defer func() { <-room }()
			out[i].Hold, _, out[i].Err = fl.Launcher.State(ctx, h)
		})
	}
	wg.Wait()
	return out
}

// Held is what fl's launcher holds. A launcher this build does not run has
// started nothing, so it holds nothing: what runs by hand is in the runtime's
// own list, which the plan leaves, and each start says the command it would
// have run.
func (fl *Crew) Held(ctx context.Context) ([]spec.Handle, error) {
	h, err := fl.Launcher.List(ctx, fl.Roster.Project)
	if errors.Is(err, spec.ErrNotRun) || errors.Is(err, spec.ErrNotBuilt) {
		return nil, nil
	}
	return h, err
}

// PaneOf is what the launcher said of an agent's pane, as read observed
// it: held, gone with its exit, or gone where it holds nothing of it.
func PaneOf(o plan.Observed, listErr error) (spec.Holding, error) {
	switch {
	case listErr != nil:
		return spec.Holding{}, listErr
	case o.Held && o.State == contract.Unknown:
		return spec.Holding{}, errors.New(o.Why)
	case o.Held:
		return spec.Holding{Is: spec.HoldHeld}, nil
	}
	return spec.Holding{Is: spec.HoldGone, Exit: o.Exit}, nil
}

// CountMachine counts every project's skein sessions, for the machine cap.
func (fl *Crew) CountMachine(ctx context.Context, w *plan.World) {
	al, ok := spec.RoleOf[spec.AllLister](fl.Launcher)
	if !ok {
		w.Fleet.MachineUnread = fmt.Sprintf("the %s launcher cannot list other projects' sessions", fl.Launcher.Name())
		return
	}
	all, err := al.ListAll(ctx)
	if err != nil {
		w.Fleet.MachineUnread = err.Error()
		return
	}
	for _, s := range all {
		if o, mine := w.Observed[s.Handle.Agent]; s.Project == fl.Roster.Project && mine && o.Dead {
			continue
		}
		w.Fleet.Machine++
		w.Fleet.MachineBy[s.Project]++
	}
}

// CountOutside counts agent, running outside the launcher, against the
// project's cap, its kind's max and its team's share.
func (fl *Crew) CountOutside(w *plan.World, agent string) {
	w.Fleet.Running++
	for _, a := range fl.Agents {
		if a.Name != agent {
			continue
		}
		w.Fleet.ByKind[a.Kind]++
		if a.Team != "" {
			w.Fleet.ByTeam[a.Team]++
		}
	}
}
