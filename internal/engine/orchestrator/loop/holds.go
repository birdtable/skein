package loop

// What a read of what runs asks its launcher, side by side, and what
// it counts of the answers.

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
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
func (c *Crew) States(ctx context.Context, held []spec.Handle) []HeldState {
	out := make([]HeldState, len(held))
	room := make(chan struct{}, statesAtOnce)
	var wg sync.WaitGroup
	for i, h := range held {
		room <- struct{}{}
		wg.Go(func() {
			defer func() { <-room }()
			// a panic is this session's error too: its hold is unread, never gone
			out[i].Err = step.Guard(ctx, func() (err error) {
				out[i].Hold, _, err = c.Launcher.State(ctx, h)
				return err
			})()
		})
	}
	wg.Wait()
	return out
}

// Held is what c's launcher holds. A launcher this build does not run has
// started nothing, so it holds nothing: what runs by hand is in the runtime's
// own list, which the plan leaves, and each start says the command it would
// have run.
func (c *Crew) Held(ctx context.Context) ([]spec.Handle, error) {
	h, err := c.Launcher.List(ctx, c.Roster.Project)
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
	case o.HeldUnread():
		return spec.Holding{}, errors.New(o.Why)
	case o.Held:
		return spec.Holding{Is: spec.HoldHeld}, nil
	}
	return spec.Holding{Is: spec.HoldGone, Exit: o.Exit}, nil
}

// listing is one ListAll's answer.
type listing struct {
	list []spec.Labelled
	err  error
}

// listOnce is what the launcher holds of the project's agents, and, where
// its ListAll is its List's own ask (spec.OneAsker, every launcher in use),
// that one ask's answer too, for the machine's count: a round lists once and
// filters it twice. Any other launcher is asked twice, List here and ListAll
// in CountMachine, and the listing is nil.
func (c *Crew) listOnce(ctx context.Context) (held []spec.Handle, all *listing, listErr error) {
	if _, ok := spec.RoleOf[spec.AllLister](c.Launcher); !ok || !c.oneAsk() {
		held, listErr = c.Held(ctx)
		return held, nil, listErr
	}
	al, _ := spec.RoleOf[spec.AllLister](c.Launcher)
	list, err := al.ListAll(ctx)
	if err != nil {
		return nil, &listing{err: err}, err
	}
	for _, s := range list {
		if s.Project == c.Roster.Project && s.Handle.Agent != "" {
			held = append(held, s.Handle)
		}
	}
	return held, &listing{list: list}, nil
}

// oneAsk is whether the launcher's ListAll is its List's own ask: a Mux says
// so for the launchers it holds, any other launcher by its own role.
func (c *Crew) oneAsk() bool {
	if m, ok := c.Launcher.(interface{ OneAsk() bool }); ok {
		return m.OneAsk()
	}
	_, one := spec.RoleOf[spec.OneAsker](c.Launcher)
	return one
}

// CountMachine counts every project's skein sessions, for the machine cap.
func (c *Crew) CountMachine(ctx context.Context, w *plan.World) {
	al, ok := spec.RoleOf[spec.AllLister](c.Launcher)
	if !ok {
		w.Fleet.MachineUnread = fmt.Sprintf("the %s launcher cannot list other projects' sessions", c.Launcher.Name())
		return
	}
	all, err := al.ListAll(ctx)
	c.countAll(w, all, err)
}

// countAll counts all, every project's skein sessions as ListAll read them
// (err, if it could not), into the machine's count.
func (c *Crew) countAll(w *plan.World, all []spec.Labelled, err error) {
	if err != nil {
		w.Fleet.MachineUnread = err.Error()
		return
	}
	for _, s := range all {
		if o, mine := w.Observed[s.Handle.Agent]; s.Project == c.Roster.Project && mine && o.Dead {
			continue
		}
		w.Fleet.Machine++
		w.Fleet.MachineBy[s.Project]++
	}
}

// CountOutside counts agent, running outside the launcher, against the
// project's cap, its kind's max and its team's share.
func (c *Crew) CountOutside(w *plan.World, agent string) {
	w.Fleet.Running++
	for _, a := range c.Agents {
		if a.Name != agent {
			continue
		}
		w.Fleet.ByKind[a.Kind]++
		if a.Team != "" {
			w.Fleet.ByTeam[a.Team]++
		}
	}
}
