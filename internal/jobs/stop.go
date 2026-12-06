package jobs

// Stop is how an agent ends its own heavy job: agents with no
// way to stop a run ran pkill -f machine-wide on 25 Oct and ended other
// agents' gates with 143 and 144. A run is found by who holds its slot,
// never by its command line, and ended by the tree skein job made for it
// (launcher.HoldJob), across process groups and sessions, through go-proc's
// EndTreeID, never by a pid or a pattern. A slot an older skein job
// wrote names a process group instead, which is still sent a terminate, for
// one release. Another's run is refused by name, and one whose holder can't
// be read is refused too.

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"time"

	"github.com/birdtable/go-proc/proc"
)

// An Owner is who asks to stop: a project's agent, as SKEIN_PROJECT and
// SKEIN_AGENT name it, or a person at a terminal, with no agent.
type Owner struct {
	Project string
	Agent   string
}

// String is the owner as Holder.Who says it.
func (o Owner) String() string {
	if o.Agent == "" {
		return "a person's terminal"
	}
	return o.Project + "/" + o.Agent
}

// owns is whether h is o's run: the same project and agent, read from the
// slot. The command is never compared: two agents run the same command.
func (o Owner) owns(h Holder) bool {
	return h.Agent == o.Agent && h.Project == o.Project
}

// StopWait is how long Stop gives a stopped run's tree after its terminate
// before the tree is killed, and then how long it waits for the slot to
// read free. An old slot's group has had a terminate alone, and a
// process that ignores it holds the slot until it exits.
var StopWait = 10 * time.Second

// stopPoll is how often Stop looks whether the slot is free.
var stopPoll = 50 * time.Millisecond

// endTree ends a run's tree by its id, a seam for the tests.
var endTree = proc.EndTreeID //nolint:gochecknoglobals // test seam: a test ends no real tree

// ErrNotYours is a run another owner holds: Stop names whose it is.
var ErrNotYours = errors.New("the run is not yours")

// ErrNoRun is a stop that found no run held at all: every slot is free.
var ErrNoRun = errors.New("nothing to stop")

// ErrUnreadOwner is a run whose holder can't be read, or that names no
// tree and no group: Stop never guesses whose it is.
var ErrUnreadOwner = errors.New("the run's owner or group can't be read")

// Stop ends owner's runs in the slots of dir, a job of slots slots: each
// run's recorded tree ended, a terminate and after StopWait a kill, or an
// old slot's group sent a terminate, then a wait of up to StopWait for its
// slot to be free. It returns the runs it stopped. With
// no run of owner's it stops nothing, and the error names who holds each
// slot, with ErrNotYours, or ErrUnreadOwner for one it can't read.
func Stop(ctx context.Context, dir string, slots int, owner Owner) ([]Holder, error) {
	return stopWhere(ctx, dir, slots, owner.String(), owner.owns)
}

// StopAny ends every run in the slots of dir, whoever's it is: a person's
// stop at a terminal, after its plan. A run whose holder can't
// be read is still refused.
func StopAny(ctx context.Context, dir string, slots int) ([]Holder, error) {
	return stopWhere(ctx, dir, slots, "anyone", func(Holder) bool { return true })
}

// stopWhere ends the runs in dir's slots that may says the caller, who,
// may stop, and refuses the rest by name.
func stopWhere(ctx context.Context, dir string, slots int, who string, may func(Holder) bool) ([]Holder, error) {
	st, err := Read(dir, slots)
	if err != nil {
		return nil, err
	}
	var mine []Holder
	var refused []error
	for _, h := range st.Holders {
		switch {
		case h.Command == unreadCommand:
			refused = append(refused, fmt.Errorf("slot %d: %w: its file is not a holder skein wrote", h.Slot, ErrUnreadOwner))
		case !may(h):
			refused = append(refused, fmt.Errorf("slot %d is %s's (%s, since %s): %w", h.Slot, h.Who(), h.Command, h.Since.Format(time.RFC3339), ErrNotYours))
		default:
			mine = append(mine, h)
		}
	}
	if len(mine) == 0 {
		if len(refused) == 0 {
			return nil, fmt.Errorf("%w: no run of %s holds a slot: every one of %d is free", ErrNoRun, who, slots)
		}
		return nil, errors.Join(append([]error{fmt.Errorf("no run of %s holds a slot", who)}, refused...)...)
	}
	var stopped []Holder
	var errs []error
	for _, h := range mine {
		if err := stopOne(ctx, dir, slots, h); err != nil {
			errs = append(errs, err)
			continue
		}
		stopped = append(stopped, h)
	}
	return stopped, errors.Join(errs...)
}

// stopOne ends h's tree, or sends an old slot's group a terminate, and
// waits for its slot to be free.
func stopOne(ctx context.Context, dir string, slots int, h Holder) error {
	if h.Tree != "" {
		end, err := endTree(proc.TreeID(h.Tree), StopWait)
		switch {
		case errors.Is(err, proc.ErrStale):
			return waitFree(ctx, dir, slots, h) // the tree has gone already
		case err != nil && len(end.Alive) == 0:
			return fmt.Errorf("slot %d, %s's %s: ending tree %s: %w", h.Slot, h.Who(), h.Command, h.Tree, err)
		case err != nil:
			return fmt.Errorf("slot %d, %s's %s: tree %s was killed, and %d of its processes still run: %w", h.Slot, h.Who(), h.Command, h.Tree, len(end.Alive), err)
		}
		return waitFree(ctx, dir, slots, h)
	}
	if h.Group <= 1 {
		return fmt.Errorf("slot %d, %s's %s: %w: no tree or process group is recorded", h.Slot, h.Who(), h.Command, ErrUnreadOwner)
	}
	if h.Group == ownGroup() {
		return fmt.Errorf("slot %d, %s's %s: group %d is the caller's own, which Stop never signals", h.Slot, h.Who(), h.Command, h.Group)
	}
	if err := kill(-h.Group, syscall.SIGTERM); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return waitFree(ctx, dir, slots, h) // the group has gone already
		}
		return fmt.Errorf("slot %d, %s's %s: a terminate to group %d: %w", h.Slot, h.Who(), h.Command, h.Group, err)
	}
	return waitFree(ctx, dir, slots, h)
}

// waitFree waits until h's slot no longer holds h's run: free, or another
// run's that says whose it is.
func waitFree(ctx context.Context, dir string, slots int, h Holder) error {
	deadline := time.Now().Add(StopWait)
	for {
		st, err := Read(dir, slots)
		if err != nil {
			return err
		}
		if gone(st, h) {
			return nil
		}
		if time.Now().After(deadline) {
			if h.Tree != "" {
				return fmt.Errorf("slot %d, %s's %s: tree %s was ended, and the slot is still held after %s", h.Slot, h.Who(), h.Command, h.Tree, StopWait)
			}
			return fmt.Errorf("slot %d, %s's %s: group %d had a terminate, and the slot is still held after %s: a process of it ignores the signal", h.Slot, h.Who(), h.Command, h.Group, StopWait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(stopPoll):
		}
	}
}

// gone is whether st's slot h.Slot no longer holds the run h: free, or held
// by another run that says whose it is. A holder whose note can't be read is
// not gone: go-files' Release removes the note before it unlocks, so h's own
// run, ending, is unread for that moment, and a new holder is unread until
// its note lands. Either is waited out, within StopWait.
func gone(st Status, h Holder) bool {
	for _, x := range st.Holders {
		if x.Slot != h.Slot {
			continue
		}
		if x.Command == unreadCommand {
			return false
		}
		return x.Tree != h.Tree || x.Group != h.Group || !x.Since.Equal(h.Since)
	}
	return true
}
