package loop

// The machine's turn on what its fleets share: the machine cap and memory.
// Each fleet's worker plans its starts in its own round, under its own
// fleet's turn, so two fleets can each count one free place, or one free
// gigabyte, before either launches, and both start into it. A start
// therefore takes the machine's turn as it launches, reads the machine's
// sessions and memory again under it, and keeps it until its launch has
// returned, when the next fleet's count sees the new session. Memory a
// start has not grown into yet is kept as the start's memory row, which
// every fleet's turn reserves until Settle has passed.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// TurnWait is how long a start waits for the machine's turn: a launch is a
// launcher's call and a row written, seconds, and Superset's workspace is
// the slowest of them. A turn not taken within it refuses the launch as
// unread (R4), and the next round plans it again. A holder that dies, even
// by kill -9, lets the turn go with its process (spec.Locker), so the next
// fleet takes it at once.
const TurnWait = 30 * time.Second

// Settle is how long a start's memory is reserved for it after its launch:
// the time a session takes to grow into what its kind is taken to need,
// before the machine's free memory shows it.
const Settle = 2 * time.Minute

// A RoomTurn is the machine's turn for the starts of one fleet.
type RoomTurn struct {
	// Locker takes the turn's lock at Path, waiting up to Wait (TurnWait
	// where 0).
	Locker spec.Locker
	Path   string
	Wait   time.Duration
	// Launcher lists every project's sessions (spec.AllLister).
	Launcher spec.Launcher
	// Dead is whether a session of the fleet's own was read as dead this
	// round, which the round's count left out too (CountMachine).
	Dead func(agent string) bool
	// Guards are the machine's: the machine cap and memory.
	Guards *contract.Registry
	// Room is the machine's room rows, where a start's memory is kept and
	// read; nil keeps and reserves none.
	Room    spec.MachineRoom
	Machine string
	Project string
	Now     func() time.Time
}

// A Take is plan.Deps.Room.
type Take = func(ctx context.Context, a plan.Agent, act plan.Action) (func(launched bool), error)

// Take is plan.Deps.Room: the turn, the machine read again under it, and
// a *plan.RoomRefusal where a no longer fits. done, told the launch was
// made, keeps a's memory row and lets the turn go.
func (t RoomTurn) Take(ctx context.Context, a plan.Agent, act plan.Action) (func(launched bool), error) {
	wait := t.Wait
	if wait <= 0 {
		wait = TurnWait
	}
	held, err := t.Locker.Lock(t.Path, wait)
	if err != nil {
		why := err.Error()
		if errors.Is(err, spec.ErrBusy) {
			why = fmt.Sprintf("another start held it for %s", wait)
		}
		return nil, &plan.RoomRefusal{Guard: spec.GuardMachine, Reason: "unread: the machine's turn was not taken, so its room was not read again as " + a.Name + " launched: " + why}
	}
	s, unread := t.read(ctx, a)
	if unread != "" {
		_ = held.Release() //nolint:errcheck // the kernel lets it go with the process
		return nil, &plan.RoomRefusal{Guard: spec.GuardMachine, Reason: "unread: " + unread}
	}
	if first, _ := contract.Check(ctx, t.Guards, s); first != nil {
		_ = held.Release() //nolint:errcheck // the kernel lets it go with the process
		return nil, &plan.RoomRefusal{Guard: first.Guard, Reason: first.Reason + ", read again as it launched"}
	}
	return func(launched bool) {
		if launched && t.Room != nil && act.Bytes > 0 {
			//nolint:errcheck // a row not kept reserves nothing for the next fleet, whose count still sees the session
			_ = t.Room.HoldRoom(ctx, spec.RoomHolding{Machine: t.Machine, Resource: spec.RoomMemory, Holder: spec.RoomHolder(t.Project, a.Name),
				Project: t.Project, Amount: act.Bytes, Since: t.Now()})
		}
		_ = held.Release() //nolint:errcheck // the kernel lets it go with the process
	}, nil
}

// read is a's start as the machine's guards read it now: every project's
// sessions counted, and the memory of the starts younger than Settle
// reserved. unread says what could not be read.
func (t RoomTurn) read(ctx context.Context, a plan.Agent) (contract.Start, string) {
	f := &contract.Fleet{MachineBy: map[string]int{}}
	s := contract.Start{Project: t.Project, Agent: a.Name, Kind: a.Kind, Team: a.Team, Fleet: f}
	al, ok := spec.RoleOf[spec.AllLister](t.Launcher)
	if !ok {
		return s, fmt.Sprintf("the %s launcher cannot list other projects' sessions", t.Launcher.Name())
	}
	all, err := al.ListAll(ctx)
	if err != nil {
		return s, "the machine's sessions: " + err.Error()
	}
	for _, l := range all {
		if l.Project == t.Project && t.Dead != nil && t.Dead(l.Handle.Agent) {
			continue
		}
		f.Machine++
		f.MachineBy[l.Project]++
	}
	if t.Room == nil {
		return s, ""
	}
	rows, err := t.Room.RoomHeld(ctx, t.Machine)
	if err != nil {
		return s, "the memory the machine's starts hold: " + err.Error()
	}
	since := t.Now().Add(-Settle)
	for _, r := range rows {
		if r.Resource == spec.RoomMemory && r.Since.After(since) {
			f.Reserved += r.Amount
		}
	}
	return s, ""
}
