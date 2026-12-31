package door

// What the door holds in memory and no table does (each fleet's reading and
// the reads held for a note), and what its keeper says of itself (the fleets
// it owns and their commits), as the Engine's own code reaches them: by a
// call, never over the socket. Each answers as its route does.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var (
	_ spec.EngineReadings  = (*Inside)(nil)
	_ spec.InboxWaiter     = (*Inside)(nil)
	_ spec.InboxNoteWaiter = (*Inside)(nil)
	_ spec.EngineStream    = (*Inside)(nil)
)

// Inside is what one door holds in memory, shared with its routes.
type Inside struct {
	k        Keeper
	readings *readings
	nudged   inboxNudges
}

func newInside(k Keeper) *Inside {
	return &Inside{k: k, readings: newReadings(k, time.Now), nudged: inboxNudges{by: map[string]*inboxWake{}}}
}

// Inside is what d holds in memory.
func (d *Door) Inside() *Inside { return d.in }

// Fleets is the fleets the engine owns, and those it can't and why.
func (in *Inside) Fleets() spec.EngineFleets {
	m := fleets(in.k.Owned())
	if r, ok := in.k.(refuser); ok {
		m.Refused = r.Refused()
	}
	return m
}

// Follow is spec.EngineStream's, over the keeper's commits.
func (in *Inside) Follow(ctx context.Context, after spec.StreamCursor) (<-chan spec.Moved, error) {
	s, ok := in.k.(spec.EngineStream)
	if !ok {
		return nil, errors.New("this engine follows no commits")
	}
	return s.Follow(ctx, after)
}

// PutReading is spec.EngineReadings'.
func (in *Inside) PutReading(_ context.Context, m spec.EngineReadingPut) error {
	if size := len(m.Report) + len(m.World); size > maxReading {
		return fmt.Errorf("%s's reading is %d bytes, over the %d a put may carry", m.Project, size, maxReading)
	}
	in.readings.put(m)
	return nil
}

// Reading is spec.EngineReadings'.
func (in *Inside) Reading(_ context.Context, project string) (spec.EngineReading, error) {
	return in.readings.read(project), nil
}

// HeldNotesWithin is spec.InboxWaiter's.
func (in *Inside) HeldNotesWithin(ctx context.Context, project, machine, agent string, wait time.Duration) ([]spec.HeldNote, error) {
	m := spec.EngineInboxAsk{Project: project, Machine: machine, Agent: agent}
	return notesOf(heldNotesWithin(ctx, in.k, &m, min(max(wait, 0), spec.EngineWaitMost)))
}

// NoteWithin is spec.InboxNoteWaiter's, every note in one answer.
func (in *Inside) NoteWithin(ctx context.Context, project, machine, agent string, after int64, wait time.Duration) ([]spec.HeldNote, error) {
	m := spec.EngineInboxAsk{Project: project, Machine: machine, Agent: agent, After: &after}
	got, err := noteWithin(ctx, in.k, &m, in.nudged.of(&m), min(max(wait, 0), spec.EngineNoteWaitMost))
	if err != nil {
		return nil, err
	}
	page := got.Notes[:0]
	for _, n := range got.Notes {
		if n.Seq > after {
			page = append(page, n)
		}
	}
	got.Notes = page
	return notesOf(got, nil)
}

// NudgeNotes is spec.InboxNoteWaiter's.
func (in *Inside) NudgeNotes(ctx context.Context, project, machine, agent string, at time.Time) error {
	rows, err := in.k.Ledger(ctx, project, false)
	if err != nil {
		return err
	}
	return in.nudged.after(handNotes)(ctx, rows, &spec.EngineInboxAsk{Project: project, Machine: machine, Agent: agent, At: at})
}

// notesOf is got's notes as rows hold them.
func notesOf(got spec.EngineInbox, err error) ([]spec.HeldNote, error) {
	if err != nil {
		return nil, err
	}
	out := make([]spec.HeldNote, 0, len(got.Notes))
	for _, n := range got.Notes {
		out = append(out, n.Note())
	}
	return out, nil
}
