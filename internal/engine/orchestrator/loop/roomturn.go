package loop

// The machine's turn on what its fleets share: the machine cap and memory.
// Each fleet's worker plans its starts in its own round, under its own
// fleet's turn, so two fleets can each count one free place, or one free
// gigabyte, before either launches, and both start into it. A start
// therefore takes the machine's turn just before its launch, reads the
// machine's sessions and memory again under it, and claims its place: its
// memory row in the machine's room, written under the turn. Then it lets
// the turn go and launches. The next fleet's count, under the turn, counts
// a claim whose session is not listed yet as a place taken, and reserves
// the memory of every claim younger than Settle, so a claim stops a second
// taker while the first launch is still being made. A claim is a memory row
// with no login row of its Since: a round writes both for an agent that runs,
// at one instant, and that agent's memory is in the machine's reading. A launch is a worktree
// and a launcher's start, up to tens of seconds; the turn is a count and a
// row, and no fleet waits on another's launch.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/plan"
)

// TurnWait is how long a start waits for the machine's turn: a turn is a
// count of the machine's sessions, a read of its room rows and one row
// written, well under a second. A turn not taken within it refuses the
// launch as unread (R4), and the next round plans it again. A holder that
// dies, even by kill -9, lets the turn go with its process (spec.Locker),
// so the next fleet takes it at once.
const TurnWait = 30 * time.Second

// Settle is how long a start's claim holds: its memory, the time a session
// takes to grow into what its kind is taken to need before the machine's
// free memory shows it, and its place, while its session is not listed
// yet. A launch longer than Settle lets its place be taken again.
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
	// Room is the machine's room rows, where a start's claim is kept and
	// read. Without it no claim can be kept, and a start is refused as
	// unread.
	Room    spec.MachineRoom
	Machine string
	Project string
	Now     func() time.Time
}

// A Take is plan.Deps.Room.
type Take = func(ctx context.Context, a plan.Agent, act plan.Action) (func(launched bool), error)

// Take is plan.Deps.Room: the turn, the machine read again under it, a's
// claim written, and the turn let go, all before a launches; a
// *plan.RoomRefusal where a no longer fits or its claim was not kept. done,
// told the launch was not made, lets a's claim go.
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
	letGo, err := step.Hold(ctx, func() { _ = held.Release() }) //nolint:errcheck // the kernel lets it go with the process
	defer letGo()
	if err != nil {
		return nil, err
	}
	s, unread := t.read(ctx, a)
	if unread != "" {
		return nil, &plan.RoomRefusal{Guard: spec.GuardMachine, Reason: "unread: " + unread}
	}
	if first, _ := contract.Check(ctx, t.Guards, s); first != nil {
		return nil, &plan.RoomRefusal{Guard: first.Guard, Reason: first.Reason + ", read again as it launched"}
	}
	holder := spec.RoomHolder(t.Project, a.Name)
	// rows left by a session that ran would keep their Since under the claim,
	// and pass for a round's; one not let go only leaves that
	for _, resource := range []string{spec.RoomMemory, spec.RoomLogin} {
		//nolint:errcheck // a room that cannot release refuses the claim below
		_ = t.Room.ReleaseRoom(ctx, t.Machine, resource, holder)
	}
	claim := spec.RoomHolding{Machine: t.Machine, Resource: spec.RoomMemory, Holder: holder, Project: t.Project, Amount: max(act.Bytes, 0), Since: t.Now()}
	if err := t.Room.HoldRoom(ctx, claim); err != nil {
		return nil, &plan.RoomRefusal{Guard: spec.GuardMachine, Reason: "unread: " + a.Name + "'s place on the machine was not claimed, so a second start could take it: " + err.Error()}
	}
	return func(launched bool) {
		if !launched {
			//nolint:errcheck // a claim not let go holds its place and memory until Settle, then nothing
			_ = t.Room.ReleaseRoom(ctx, t.Machine, spec.RoomMemory, holder)
		}
	}, nil
}

// read is a's start as the machine's guards read it now: every project's
// sessions counted, with every claim whose session is not listed yet, and
// the memory of the claims younger than Settle reserved. unread says what
// could not be read.
func (t RoomTurn) read(ctx context.Context, a plan.Agent) (contract.Start, string) {
	f := &contract.Fleet{MachineBy: map[string]int{}}
	s := contract.Start{Project: t.Project, Agent: a.Name, Kind: a.Kind, Team: a.Team, Fleet: f}
	if t.Room == nil {
		return s, "the machine's room is not kept here, so " + a.Name + "'s place could not be claimed"
	}
	al, ok := spec.RoleOf[spec.AllLister](t.Launcher)
	if !ok {
		return s, fmt.Sprintf("the %s launcher cannot list other projects' sessions", t.Launcher.Name())
	}
	all, err := al.ListAll(ctx)
	if err != nil {
		return s, "the machine's sessions: " + err.Error()
	}
	type session struct{ project, agent string }
	listed := make(map[session]bool, len(all))
	for _, l := range all {
		listed[session{l.Project, l.Handle.Agent}] = true
		if l.Project == t.Project && t.Dead != nil && t.Dead(l.Handle.Agent) {
			continue
		}
		f.Machine++
		f.MachineBy[l.Project]++
	}
	rows, err := t.Room.RoomHeld(ctx, t.Machine)
	if err != nil {
		return s, "the places and memory the machine's starts claimed: " + err.Error()
	}
	since, own := t.Now().Add(-Settle), spec.RoomHolder(t.Project, a.Name)
	logins := map[string]time.Time{}
	for _, r := range rows {
		if r.Resource == spec.RoomLogin {
			logins[r.Holder] = r.Since
		}
	}
	for _, r := range rows {
		ran, running := logins[r.Holder]
		if r.Resource != spec.RoomMemory || !r.Since.After(since) || r.Holder == own || (running && ran.Equal(r.Since)) {
			continue
		}
		f.Reserved += r.Amount
		agent, _ := strings.CutPrefix(strings.TrimPrefix(r.Holder, r.Project), "/")
		if !listed[session{r.Project, agent}] {
			// a start claimed its place and is launching
			f.Machine++
			f.MachineBy[r.Project]++
		}
	}
	return s, ""
}
