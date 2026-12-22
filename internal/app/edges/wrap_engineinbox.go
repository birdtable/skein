package edges

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapInboxRows returns a spec.InboxRows that calls rows through r, its
// target the fleet: an edge event for each note held, handed or dropped,
// and for a read only where it fails, as the hook and every watch read an
// agent's inbox over and over, which would otherwise be most of the spool.
// l, the engine door's row, is registered in Linked; it is an error only
// where Register refuses l. It holds no state of its own and changes no
// argument and no result (7.7 rule 10).
func WrapInboxRows(rows spec.InboxRows, r *Recorder, l Link) (spec.InboxRows, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return inboxRowsEdge{rows: rows, r: r, adapter: l.Adapter}, nil
}

type inboxRowsEdge struct {
	rows    spec.InboxRows
	r       *Recorder
	adapter string
}

func (w inboxRowsEdge) call(ctx context.Context, op, project string, do func() error) error {
	return w.r.CallContext(ctx, w.adapter, op, project, func() (Sent, error) { return Sent{}, do() })
}

// HoldNote is spec.InboxRows' HoldNote, recorded.
func (w inboxRowsEdge) HoldNote(ctx context.Context, n spec.HeldNote) error {
	return w.call(ctx, "inbox-hold", n.Project, func() error { return w.rows.HoldNote(ctx, n) })
}

// HeldNotes is spec.InboxRows' HeldNotes, recorded where it fails.
func (w inboxRowsEdge) HeldNotes(ctx context.Context, project, machine, agent string) (notes []spec.HeldNote, err error) {
	e, err := w.r.run(w.adapter, "inbox-held", project, func() (Sent, error) {
		notes, err = w.rows.HeldNotes(ctx, project, machine, agent)
		return Sent{}, err
	})
	if err != nil {
		w.r.record(e)
	}
	return notes, err
}

// HeldNotesWithin is spec.InboxWaiter's, recorded where it fails; over rows
// that cannot hold a read it is HeldNotes at once.
func (w inboxRowsEdge) HeldNotesWithin(ctx context.Context, project, machine, agent string, wait time.Duration) (notes []spec.HeldNote, err error) {
	held, ok := w.rows.(spec.InboxWaiter)
	if !ok {
		return w.HeldNotes(ctx, project, machine, agent)
	}
	e, err := w.r.run(w.adapter, "inbox-held", project, func() (Sent, error) {
		notes, err = held.HeldNotesWithin(ctx, project, machine, agent, wait)
		return Sent{}, err
	})
	if err != nil {
		w.r.record(e)
	}
	return notes, err
}

// NoteWithin is spec.InboxNoteWaiter's, recorded where it fails; over rows
// that hold no read until a note comes it says so, and the inbox's reader
// looks for itself.
func (w inboxRowsEdge) NoteWithin(ctx context.Context, project, machine, agent string, after int64, wait time.Duration) (notes []spec.HeldNote, err error) {
	held, ok := w.rows.(spec.InboxNoteWaiter)
	if !ok {
		return nil, spec.ErrNoNoteWait
	}
	e, err := w.r.run(w.adapter, "inbox-held", project, func() (Sent, error) {
		notes, err = held.NoteWithin(ctx, project, machine, agent, after, wait)
		return Sent{}, err
	})
	if err != nil && ctx.Err() == nil { // a wait its caller gave up is no failure of the edge
		w.r.record(e)
	}
	return notes, err
}

// NudgeNotes is spec.InboxNoteWaiter's, recorded; over rows that hold no
// read it says so.
func (w inboxRowsEdge) NudgeNotes(ctx context.Context, project, machine, agent string, at time.Time) error {
	held, ok := w.rows.(spec.InboxNoteWaiter)
	if !ok {
		return spec.ErrNoNoteWait
	}
	return w.call(ctx, "inbox-nudge", project, func() error { return held.NudgeNotes(ctx, project, machine, agent, at) })
}

// FleetHeldNotes is spec.InboxFleetRows', recorded where it fails; over
// rows that cannot list a fleet's notes it says so, and the inbox reads
// each agent's instead.
func (w inboxRowsEdge) FleetHeldNotes(ctx context.Context, project, machine string) (notes []spec.HeldNote, err error) {
	fleet, ok := w.rows.(spec.InboxFleetRows)
	if !ok {
		return nil, spec.ErrNoFleetNotes
	}
	e, err := w.r.run(w.adapter, "inbox-held", project, func() (Sent, error) {
		notes, err = fleet.FleetHeldNotes(ctx, project, machine)
		return Sent{}, err
	})
	if err != nil {
		w.r.record(e)
	}
	return notes, err
}

// HandNotes is spec.InboxRows' HandNotes, recorded.
func (w inboxRowsEdge) HandNotes(ctx context.Context, project, machine, agent string, ids []string, at time.Time) error {
	return w.call(ctx, "inbox-hand", project, func() error { return w.rows.HandNotes(ctx, project, machine, agent, ids, at) })
}

// DropNotes is spec.InboxRows' DropNotes, recorded.
func (w inboxRowsEdge) DropNotes(ctx context.Context, project, machine, agent string, l spec.LetGo) error {
	return w.call(ctx, "inbox-drop", project, func() error { return w.rows.DropNotes(ctx, project, machine, agent, l) })
}
