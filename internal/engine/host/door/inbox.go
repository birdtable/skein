package door

// A fleet's inbox, the notes its Host holds for the agents on its machine:
// POST InboxHoldPath holds one, POST InboxHeldPath reads an agent's, and
// POST InboxHandPath and InboxDropPath mark some handed out or let them go,
// each through the fleet's one writer, a note the record refuses a 400 and
// a fleet whose rows keep no inbox a 500. The inbox needs no owned fleet:
// each call opens the fleet's database by name, as the ledger's do. A note
// held makes the database where there is none, as a ledger line does, and
// a fleet with no database has no note to read, hand or drop.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The inbox's paths.
const (
	InboxHoldPath  = spec.EngineInboxHoldPath
	InboxHeldPath  = spec.EngineInboxHeldPath
	InboxHandPath  = spec.EngineInboxHandPath
	InboxDropPath  = spec.EngineInboxDropPath
	InboxFleetPath = spec.EngineInboxFleetPath
)

// errNoInbox is a fleet whose rows keep no inbox.
var errNoInbox = errors.New("this fleet's database keeps no inbox")

// inboxRoutes adds the inbox's hold, read, hand and drop to mux, the fleets
// k owns.
func inboxRoutes(mux *http.ServeMux, k Keeper) {
	into := func(ctx context.Context, fleet string) (Rows, error) { return k.Ledger(ctx, fleet, true) }
	byName := func(ctx context.Context, fleet string) (Rows, error) { return k.Ledger(ctx, fleet, false) }
	writeInto(mux, into, InboxHoldPath, maxBody, noteHead, holdNote)
	mux.HandleFunc("POST "+InboxHeldPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineInboxAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		got, err := heldNotesWithin(r.Context(), k, &m, waitOf(r))
		if err == nil {
			got, err = inboxPage(got, m.After)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, got)
	})
	mux.HandleFunc("POST "+InboxFleetPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineInboxAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		got, err := fleetNotes(r.Context(), k, &m)
		if err == nil {
			got, err = fleetPage(got, m.Agent, m.After)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, got)
	})
	writeInto(mux, byName, InboxHandPath, maxBody, inboxHead, handNotes)
	writeInto(mux, byName, InboxDropPath, maxBody, inboxHead, dropNotes)
}

// waitOf is r's ?wait, at most spec.EngineWaitMost; none where it is not a
// duration.
func waitOf(r *http.Request) time.Duration {
	wait, err := time.ParseDuration(r.URL.Query().Get("wait"))
	if err != nil || wait < 0 {
		return 0
	}
	return min(wait, spec.EngineWaitMost)
}

// heldNotesWithin is heldNotes, held up to wait while the agent has an
// undelivered note, one that is not quiet. It sleeps on the engine's stream
// of commits and reads again only when the fleet's inbox moved, whichever
// path wrote it, and once more as the wait ends. A stream that ends, as when
// the engine stops, ends the wait; with none to follow, the read at the
// wait's end is the one that sees a note let go.
func heldNotesWithin(ctx context.Context, k Keeper, m *spec.EngineInboxAsk, wait time.Duration) (spec.EngineInbox, error) {
	if wait <= 0 {
		return heldNotes(ctx, k, m)
	}
	fctx, end := context.WithCancel(ctx)
	defer end()
	var moved <-chan spec.Moved
	if s, ok := k.(spec.EngineStream); ok {
		moved, _ = s.Follow(fctx, spec.StreamCursor{}) //nolint:errcheck // not followed as the engine stops: the wait's end reads
	}
	over := time.After(wait)
	for {
		got, err := heldNotes(ctx, k, m)
		if err != nil || !undelivered(got) {
			return got, err
		}
		for woken := false; !woken; {
			select {
			case <-ctx.Done():
				return got, nil
			case <-over:
				return heldNotes(ctx, k, m)
			case mv, ok := <-moved:
				if !ok {
					return got, nil
				}
				woken = mv.Project == m.Project && (mv.Table == spec.MovedInbox || mv.Table == "")
			}
		}
	}
}

// undelivered is whether got holds a note that wakes its agent.
func undelivered(got spec.EngineInbox) bool {
	for _, n := range got.Notes {
		if !n.Quiet {
			return true
		}
	}
	return false
}

// inboxPage is the page of got that one answer holds: the notes marked
// after after, every one where nil, up to spec.DoorPageBytes, though never
// less than one note. A held read waits on the whole inbox, then answers
// its page.
func inboxPage(got spec.EngineInbox, after *int64) (spec.EngineInbox, error) {
	out := spec.EngineInbox{Contract: got.Contract, Notes: []spec.EngineNote{}}
	size := 0
	for _, n := range got.Notes {
		if after != nil && n.Seq <= *after {
			continue
		}
		line, err := json.Marshal(n)
		if err != nil {
			return spec.EngineInbox{}, fmt.Errorf("the size of the note %s: %w", n.ID, err)
		}
		size += len(line) + 1
		if len(out.Notes) > 0 && size > spec.DoorPageBytes {
			out.More = true
			return out, nil
		}
		out.Notes = append(out.Notes, n)
	}
	return out, nil
}

// fleetPage is the page of got, a fleet's notes by agent and then by mark,
// that one answer holds: the notes after agent's mark after, every one where
// agent is "", up to spec.DoorPageBytes, though never less than one note.
func fleetPage(got spec.EngineInbox, agent string, after *int64) (spec.EngineInbox, error) {
	out := spec.EngineInbox{Contract: got.Contract, Notes: []spec.EngineNote{}}
	size := 0
	for _, n := range got.Notes {
		if agent != "" && (n.Agent < agent || (n.Agent == agent && after != nil && n.Seq <= *after)) {
			continue
		}
		line, err := json.Marshal(n)
		if err != nil {
			return spec.EngineInbox{}, fmt.Errorf("the size of the note %s: %w", n.ID, err)
		}
		size += len(line) + 1
		if len(out.Notes) > 0 && size > spec.DoorPageBytes {
			out.More = true
			return out, nil
		}
		out.Notes = append(out.Notes, n)
	}
	return out, nil
}

// fleetNotes is every agent's held notes of the fleet m names, none in a
// fleet with no database.
func fleetNotes(ctx context.Context, k Keeper, m *spec.EngineInboxAsk) (spec.EngineInbox, error) {
	rows, err := k.Ledger(ctx, m.Project, false)
	if err != nil || rows == nil {
		return spec.EngineInbox{Contract: spec.DoorVersion, Notes: []spec.EngineNote{}}, err
	}
	in, ok := rows.(spec.InboxFleetRows)
	if !ok {
		return spec.EngineInbox{}, errNoInbox
	}
	got, err := in.FleetHeldNotes(ctx, m.Project, m.Machine)
	if err != nil {
		return spec.EngineInbox{}, err
	}
	notes := make([]spec.EngineNote, 0, len(got))
	for _, n := range got {
		e := spec.NoteOf(n)
		e.Contract = 0
		notes = append(notes, e)
	}
	return spec.EngineInbox{Contract: spec.DoorVersion, Notes: notes}, nil
}

// inbox is r's inbox, or why it has none.
func inbox(r Rows) (spec.InboxRows, error) {
	in, ok := r.(spec.InboxRows)
	if !ok {
		return nil, errNoInbox
	}
	return in, nil
}

func noteHead(m *spec.EngineNote) (contract *int, fleet string) { return &m.Contract, m.Project }

func holdNote(ctx context.Context, r Rows, m *spec.EngineNote) error {
	in, err := inbox(r)
	if err != nil {
		return err
	}
	return in.HoldNote(ctx, m.Note())
}

func inboxHead(m *spec.EngineInboxAsk) (contract *int, fleet string) { return &m.Contract, m.Project }

// heldNotes is the held notes of the agent m names, none in a fleet with
// no database.
func heldNotes(ctx context.Context, k Keeper, m *spec.EngineInboxAsk) (spec.EngineInbox, error) {
	rows, err := k.Ledger(ctx, m.Project, false)
	if err != nil || rows == nil {
		return spec.EngineInbox{Contract: spec.DoorVersion, Notes: []spec.EngineNote{}}, err
	}
	in, err := inbox(rows)
	if err != nil {
		return spec.EngineInbox{}, err
	}
	got, err := in.HeldNotes(ctx, m.Project, m.Machine, m.Agent)
	if err != nil {
		return spec.EngineInbox{}, err
	}
	notes := make([]spec.EngineNote, 0, len(got))
	for _, n := range got {
		e := spec.NoteOf(n)
		e.Contract = 0
		notes = append(notes, e)
	}
	return spec.EngineInbox{Contract: spec.DoorVersion, Notes: notes}, nil
}

func handNotes(ctx context.Context, r Rows, m *spec.EngineInboxAsk) error {
	if r == nil {
		return nil // no database, no note
	}
	in, err := inbox(r)
	if err != nil {
		return err
	}
	return in.HandNotes(ctx, m.Project, m.Machine, m.Agent, m.IDs, m.At)
}

func dropNotes(ctx context.Context, r Rows, m *spec.EngineInboxAsk) error {
	if r == nil {
		return nil // no database, no note
	}
	in, err := inbox(r)
	if err != nil {
		return err
	}
	return in.DropNotes(ctx, m.Project, m.Machine, m.Agent, spec.LetGo{IDs: m.IDs, At: m.At, Why: m.Why})
}
