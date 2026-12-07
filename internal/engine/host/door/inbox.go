package door

// A fleet's inbox, the notes its Host holds for the agents on its machine:
// POST InboxHoldPath holds one, POST InboxHeldPath reads an agent's, and
// POST InboxHandPath and InboxDropPath mark some handed out or let them go,
// each through the fleet's one writer, a note the record refuses a 400 and
// a fleet whose rows keep no inbox a 500.

import (
	"context"
	"errors"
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

// inboxRoutes adds the inbox's hold, read, hand and drop to mux, the fleets
// k owns.
func inboxRoutes(mux *http.ServeMux, k Keeper) {
	write(mux, k, InboxHoldPath, noteHead, holdNote)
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
	write(mux, k, InboxHandPath, inboxHead, handNotes)
	write(mux, k, InboxDropPath, inboxHead, dropNotes)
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

// heldNotes is the held notes of the agent m names, in a fleet k owns.
func heldNotes(ctx context.Context, k Keeper, m *spec.EngineInboxAsk) (spec.EngineInbox, error) {
	rows, err := k.Rows(m.Project)
	if err != nil {
		return spec.EngineInbox{}, err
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
	in, err := inbox(r)
	if err != nil {
		return err
	}
	return in.HandNotes(ctx, m.Project, m.Machine, m.Agent, m.IDs, m.At)
}

func dropNotes(ctx context.Context, r Rows, m *spec.EngineInboxAsk) error {
	in, err := inbox(r)
	if err != nil {
		return err
	}
	return in.DropNotes(ctx, m.Project, m.Machine, m.Agent, m.IDs)
}
