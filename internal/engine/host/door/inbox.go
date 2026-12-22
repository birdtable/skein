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
	"slices"
	"sync"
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
	nudged := inboxNudges{by: map[string]*inboxWake{}}
	writeInto(mux, into, InboxHoldPath, maxBody, noteHead, holdNote)
	mux.HandleFunc("POST "+InboxHeldPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineInboxAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		var got spec.EngineInbox
		var err error
		if r.URL.Query().Get("until") == "note" {
			got, err = noteWithin(r.Context(), k, &m, nudged.of(&m), waitUpTo(r, spec.EngineNoteWaitMost))
		} else {
			got, err = heldNotesWithin(r.Context(), k, &m, waitOf(r))
		}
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
	writeInto(mux, byName, InboxHandPath, maxBody, inboxHead, nudged.after(handNotes))
	writeInto(mux, byName, InboxDropPath, maxBody, inboxHead, dropNotes)
}

// inboxWake wakes the reads held for a note of one agent when its inbox is
// nudged: a channel closed and replaced by each nudge.
type inboxWake struct {
	mu sync.Mutex
	ch chan struct{}
}

// next is the channel the next wake closes.
func (w *inboxWake) next() <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ch == nil {
		w.ch = make(chan struct{})
	}
	return w.ch
}

func (w *inboxWake) fire() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ch != nil {
		close(w.ch)
		w.ch = nil
	}
}

// inboxNudges is each agent's reads held for a note, woken by a nudge of its
// inbox alone: a hand-out that names no note.
type inboxNudges struct {
	mu sync.Mutex
	by map[string]*inboxWake
}

// of is the wake of the agent m names.
func (n *inboxNudges) of(m *spec.EngineInboxAsk) *inboxWake {
	key := m.Project + "/" + m.Machine + "/" + m.Agent
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.by[key] == nil {
		n.by[key] = &inboxWake{}
	}
	return n.by[key]
}

// after is hand, then the agent's wake where it named no note.
func (n *inboxNudges) after(hand func(context.Context, Rows, *spec.EngineInboxAsk) error) func(context.Context, Rows, *spec.EngineInboxAsk) error {
	return func(ctx context.Context, r Rows, m *spec.EngineInboxAsk) error {
		err := hand(ctx, r, m)
		if err == nil && len(m.IDs) == 0 {
			n.of(m).fire()
		}
		return err
	}
}

// noteWithin is heldNotes, held up to wait until the agent has a note that
// wakes it marked after m.After, or its inbox is nudged. It follows the
// Engine's commits and reads the table again only where one held a note for
// the agent, so a read held over a quiet inbox leaves the fleet's database
// to its idle close. Where the commits can't be followed, or stop, as when
// the Engine does, it answers what it read.
func noteWithin(ctx context.Context, k Keeper, m *spec.EngineInboxAsk, nudged *inboxWake, wait time.Duration) (spec.EngineInbox, error) {
	held, cancel := context.WithTimeout(ctx, wait) // the wait's; a read is the call's, so a wait that is over still answers
	defer cancel()
	nudge := nudged.next()
	var moved <-chan spec.Moved // followed before the read, so a note between the two is not missed
	if s, ok := k.(spec.EngineStream); ok {
		moved, _ = s.Follow(held, spec.StreamCursor{}) //nolint:errcheck // an Engine that is stopping: answered at once
	}
	for {
		got, err := heldNotes(ctx, k, m)
		if err != nil || moved == nil || wakesAfter(got, m.After) || !noteHeld(held, m, moved, nudge) {
			return got, err
		}
	}
}

// noteHeld waits for a commit that held a note for the agent m names: false
// where its inbox was nudged, ctx ended or the commits did, first.
func noteHeld(ctx context.Context, m *spec.EngineInboxAsk, moved <-chan spec.Moved, nudge <-chan struct{}) bool {
	for {
		select {
		case <-nudge:
			return false
		case <-ctx.Done():
			return false
		case c, ok := <-moved:
			if !ok {
				return false
			}
			if c.Project == m.Project && c.Table == spec.MovedInbox && c.Agent == m.Agent {
				return true
			}
		}
	}
}

// wakesAfter is whether got holds a note marked after after, any where nil,
// that wakes its agent.
func wakesAfter(got spec.EngineInbox, after *int64) bool {
	return slices.ContainsFunc(got.Notes, func(n spec.EngineNote) bool { return !n.Quiet && (after == nil || n.Seq > *after) })
}

// waitOf is r's ?wait, at most spec.EngineWaitMost.
func waitOf(r *http.Request) time.Duration { return waitUpTo(r, spec.EngineWaitMost) }

// waitUpTo is r's ?wait, at most most; none where it is not a duration.
func waitUpTo(r *http.Request, most time.Duration) time.Duration {
	wait, err := time.ParseDuration(r.URL.Query().Get("wait"))
	if err != nil || wait < 0 {
		return 0
	}
	return min(wait, most)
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
