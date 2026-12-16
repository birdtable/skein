package loop

// A send's room check from the Engine's kept agent rows, and the launch's
// own count of the room, read live. The rows are each agent's state as the
// Engine folds what it is told (a start, a park, a close, a session's start
// and end, a round's sight), so a kept world older than KeptYoung still
// counts what runs while no row moved after it. That only shapes what a
// send says: the launch reads the launcher's list again and decides (R4).

import (
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// KeptStill is how old a kept world a send may plan from where the
// Engine's agent rows vouch for it (Vouched): past it, a send reads live,
// as the busy and idle a world holds go on changing with no row moving.
const KeptStill = 2 * time.Minute

// Vouched is whether rows, the fleet's agent rows as the Engine keeps them,
// say that what s counts running still runs: no row came to its state
// after s was read, and as many rows are running as s counts. A row that
// moved, or a count that differs (a session the Engine was not told of, an
// agent on another machine), leaves s to its age alone.
func Vouched(s Snapshot, rows []spec.AgentState) bool {
	running := 0
	for _, r := range rows {
		if r.Since.After(s.At) {
			return false
		}
		if r.State == spec.AgentRunning {
			running++
		}
	}
	return running == s.Fleet.Running
}

// keptReach is how old a kept world s may be for c's command at now: still,
// and vouched, where it is past KeptYoung and c's agent rows vouch for it;
// KeptYoung otherwise. The rows are asked only past KeptYoung, so a young
// world costs no ask.
func (c *Crew) keptReach(ctx context.Context, s Snapshot, now time.Time) (reach time.Duration, vouched bool) {
	if c.AgentRows == nil || now.Sub(s.At) <= KeptYoung {
		return KeptYoung, false
	}
	ctx, cancel := context.WithTimeout(ctx, readingWithin)
	defer cancel()
	rows, err := c.AgentRows(ctx)
	if err != nil || !Vouched(s, rows) {
		return KeptYoung, false
	}
	return KeptStill, true
}

// roomGuards are the guards the launch asks again from the launcher's
// list: the project's room. The machine's and memory are the machine's
// turn's (Deps.Room where one is set), and the rest do not move between a
// plan and its launch.
var roomGuards = map[string]bool{spec.GuardCap: true, spec.GuardShare: true, spec.GuardKind: true} //nolint:gochecknoglobals // a set, read only

// Seats is plan.Deps.Seats for c, with guards the plan's: the sessions c's
// launcher holds of the project, listed again as a start launches and
// counted by team and kind as a round counts them, a's own left out, and
// the cap, the share and a's kind's max asked of that count. A full one is
// a *plan.RoomRefusal saying so; a list that can't be read is an error,
// and the launch is refused (R4).
func (c *Crew) Seats(guards *contract.Registry) func(ctx context.Context, a plan.Agent, act plan.Action) error {
	return func(ctx context.Context, a plan.Agent, _ plan.Action) error {
		f, err := c.liveFleet(ctx, a.Name)
		if err != nil {
			return err
		}
		s := contract.Start{Project: c.Roster.Project, Agent: a.Name, Kind: a.Kind, Team: a.Team, KindMax: a.Effective.Limits.KindMax, Fleet: &f}
		for _, g := range guards.All() {
			if !roomGuards[g.Name()] {
				continue
			}
			if v := g.Check(ctx, s); v.Refused {
				return &plan.RoomRefusal{Guard: g.Name(), Reason: v.Reason + ", read again from the launcher as the start launched"}
			}
		}
		return nil
	}
}

// liveFleet is the project's running sessions as c's launcher lists them
// now, but self's: by team and kind, an instance by its own. It is one
// List: a session's state is read again only where the plan's read found
// it dead, since it may have been started again under its name; any other
// is counted as held, so one that died since is counted, which can queue a
// start a round would admit and never starts one past the room. A state
// that can't be read is counted, as a round counts it held.
func (c *Crew) liveFleet(ctx context.Context, self string) (contract.Fleet, error) {
	f := contract.Fleet{ByTeam: map[string]int{}, ByKind: map[string]int{}}
	held, err := c.Held(ctx)
	if err != nil {
		return f, fmt.Errorf("the %s launcher could not list what it holds: %w", c.Launcher.Name(), err)
	}
	by := make(map[string]plan.Agent, len(c.Agents))
	for _, a := range c.Agents {
		by[a.Name] = a
	}
	for _, h := range held {
		if h.Agent == self || c.deadStill(ctx, h) {
			continue
		}
		kind, team := h.Agent, ""
		if a, ok := by[h.Agent]; ok {
			kind, team = a.Kind, a.Team
		}
		f.Running++
		f.ByKind[kind]++
		if team != "" {
			f.ByTeam[team]++
		}
	}
	return f, nil
}

// deadStill is whether h is a session the plan's read found dead and its
// launcher still says is: its state read again, the one State call a
// launch makes for it.
func (c *Crew) deadStill(ctx context.Context, h spec.Handle) bool {
	if o, ok := c.World.Observed[h.Agent]; !ok || !o.Dead || o.Handle.Key != h.Key {
		return false
	}
	hold, _, err := c.Launcher.State(ctx, h)
	return err == nil && hold.Is != spec.HoldHeld && hold.Is != spec.HoldUnread
}
