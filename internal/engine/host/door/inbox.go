package door

// A fleet's inbox, the notes its Host holds for the agents on its machine:
// POST InboxHoldPath holds one, POST InboxHeldPath reads an agent's, and
// POST InboxHandPath and InboxDropPath mark some handed out or let them go,
// each through the fleet's one writer, a note the record refuses a 400 and
// a fleet whose rows keep no inbox a 500. The inbox needs no owned fleet:
// each call opens the fleet's database by name, as the ledger's do, and
// makes none. A fleet with no database has no note to read, hand or drop,
// and a note for it is refused (404), naming what makes one.

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The inbox's paths.
const (
	InboxHoldPath = spec.EngineInboxHoldPath
	InboxHeldPath = spec.EngineInboxHeldPath
	InboxHandPath = spec.EngineInboxHandPath
	InboxDropPath = spec.EngineInboxDropPath
)

// errNoInbox is a fleet whose rows keep no inbox.
var errNoInbox = errors.New("this fleet's database keeps no inbox")

// noDatabase is a note for fleet, which has no database on this machine.
func noDatabase(fleet string) error {
	return fmt.Errorf("%s has no database on this machine, so its notes have nowhere to wait: skein setup --apply makes it: %w", fleet, ErrNotOwned)
}

// inboxRoutes adds the inbox's hold, read, hand and drop to mux, the fleets
// k owns.
func inboxRoutes(mux *http.ServeMux, k Keeper) {
	byName := func(fleet string) (Rows, error) { return k.Ledger(fleet, false) }
	writeInto(mux, byName, InboxHoldPath, maxBody, noteHead, holdNote)
	mux.HandleFunc("POST "+InboxHeldPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineInboxAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		got, err := heldNotes(r.Context(), k, &m)
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, got)
	})
	writeInto(mux, byName, InboxHandPath, maxBody, inboxHead, handNotes)
	writeInto(mux, byName, InboxDropPath, maxBody, inboxHead, dropNotes)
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
	if r == nil {
		return noDatabase(m.Project)
	}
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
	rows, err := k.Ledger(m.Project, false)
	if err != nil || rows == nil {
		return spec.EngineInbox{Contract: spec.ContractVersion, Notes: []spec.EngineNote{}}, err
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
	return spec.EngineInbox{Contract: spec.ContractVersion, Notes: notes}, nil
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
	return in.DropNotes(ctx, m.Project, m.Machine, m.Agent, m.IDs)
}
