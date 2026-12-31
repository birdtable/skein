package main

// The stop holds and the inbox as this process's own code reaches them: from
// the fleets' databases it holds open (inprocess.go), never over its own
// socket. A read of a fleet with no database finds nothing and makes none, as
// the door's does.

import (
	"context"
	"errors"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var (
	_ spec.HoldRows        = (*ownRows)(nil)
	_ spec.InboxRows       = (*ownInbox)(nil)
	_ spec.InboxFleetRows  = (*ownInbox)(nil)
	_ spec.InboxWaiter     = (*ownInbox)(nil)
	_ spec.InboxNoteWaiter = (*ownInbox)(nil)
)

var (
	errNoHolds = errors.New("this fleet's database keeps no holds")
	errNoInbox = errors.New("this fleet's database keeps no inbox")
)

// part is the part P of fleet's rows, none with no error for a read (write
// false) of a fleet with no database, and missing where its rows keep no P.
func part[P any](ctx context.Context, r *ownRows, fleet string, write bool, missing error) (p P, ok bool, err error) {
	rows, err := r.rows(ctx, fleet, write)
	if err != nil || rows == nil {
		return p, false, err
	}
	if p, ok = rows.(P); !ok {
		return p, false, missing
	}
	return p, true, nil
}

// Holds is spec.HoldRows'.
func (r *ownRows) Holds(ctx context.Context, project string) ([]spec.StopHold, error) {
	h, ok, err := part[spec.HoldRows](ctx, r, project, false, errNoHolds)
	if !ok {
		return nil, err
	}
	return h.Holds(ctx, project)
}

// PutHolds is spec.HoldRows'. holds all name one fleet.
func (r *ownRows) PutHolds(ctx context.Context, holds []spec.StopHold, overStops bool) error {
	if len(holds) == 0 {
		return nil
	}
	h, ok, err := part[spec.HoldRows](ctx, r, holds[0].Project, true, errNoHolds)
	if !ok {
		return err
	}
	return h.PutHolds(ctx, holds, overStops)
}

// ReleaseHolds is spec.HoldRows'.
func (r *ownRows) ReleaseHolds(ctx context.Context, project string, agents []string, scope string) ([]string, error) {
	h, ok, err := part[spec.HoldRows](ctx, r, project, false, errNoHolds)
	if !ok {
		return nil, err
	}
	return h.ReleaseHolds(ctx, project, agents, scope)
}

// ownInbox is the fleets' inbox tables in this process, and the reads the
// door holds until a note comes or goes, which no row keeps (owndoor.go).
type ownInbox struct{ rows *ownRows }

// HoldNote is spec.InboxRows'.
func (i *ownInbox) HoldNote(ctx context.Context, n spec.HeldNote) error {
	in, ok, err := part[spec.InboxRows](ctx, i.rows, n.Project, true, errNoInbox)
	if !ok {
		return err
	}
	return in.HoldNote(ctx, n)
}

// HeldNotes is spec.InboxRows'.
func (i *ownInbox) HeldNotes(ctx context.Context, project, machine, agent string) ([]spec.HeldNote, error) {
	in, ok, err := part[spec.InboxRows](ctx, i.rows, project, false, errNoInbox)
	if !ok {
		return nil, err
	}
	return in.HeldNotes(ctx, project, machine, agent)
}

// HandNotes is spec.InboxRows'.
func (i *ownInbox) HandNotes(ctx context.Context, project, machine, agent string, ids []string, at time.Time) error {
	in, ok, err := part[spec.InboxRows](ctx, i.rows, project, false, errNoInbox)
	if !ok {
		return err
	}
	return in.HandNotes(ctx, project, machine, agent, ids, at)
}

// DropNotes is spec.InboxRows'.
func (i *ownInbox) DropNotes(ctx context.Context, project, machine, agent string, l spec.LetGo) error {
	in, ok, err := part[spec.InboxRows](ctx, i.rows, project, false, errNoInbox)
	if !ok {
		return err
	}
	return in.DropNotes(ctx, project, machine, agent, l)
}

// FleetHeldNotes is spec.InboxFleetRows'.
func (i *ownInbox) FleetHeldNotes(ctx context.Context, project, machine string) ([]spec.HeldNote, error) {
	in, ok, err := part[spec.InboxFleetRows](ctx, i.rows, project, false, errNoInbox)
	if !ok {
		return nil, err
	}
	return in.FleetHeldNotes(ctx, project, machine)
}

// HeldNotesWithin is spec.InboxWaiter's.
func (i *ownInbox) HeldNotesWithin(ctx context.Context, project, machine, agent string, wait time.Duration) ([]spec.HeldNote, error) {
	in, err := i.rows.doorHeld()
	if err != nil {
		return nil, err
	}
	return in.HeldNotesWithin(ctx, project, machine, agent, wait)
}

// NoteWithin is spec.InboxNoteWaiter's.
func (i *ownInbox) NoteWithin(ctx context.Context, project, machine, agent string, after int64, wait time.Duration) ([]spec.HeldNote, error) {
	in, err := i.rows.doorHeld()
	if err != nil {
		return nil, err
	}
	return in.NoteWithin(ctx, project, machine, agent, after, wait)
}

// NudgeNotes is spec.InboxNoteWaiter's.
func (i *ownInbox) NudgeNotes(ctx context.Context, project, machine, agent string, at time.Time) error {
	in, err := i.rows.doorHeld()
	if err != nil {
		return err
	}
	return in.NudgeNotes(ctx, project, machine, agent, at)
}
