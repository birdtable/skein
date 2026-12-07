//go:build cgo

package store

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The Host's inbox holds an agent's notes until its session takes them: a
// note is read back whole, by the mark each was given as it was held, the
// marks rising; a note held again by its id changes nothing and keeps its
// mark; a handed note keeps the first time it was handed, a
// dropped one is gone, another agent's or machine's notes are not this
// agent's, and a note with no id is refused. Each write is told as a move
// of inbox.
//
// What it costs when this fails: a note reaches the session twice, never,
// or out of order, or a quiet one wakes the agent; or a held note is lost
// as the engine restarts, since the inbox is no longer a file.
func TestTheInboxHoldsAnAgentsNotesUntilTheyAreTaken(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	var mu sync.Mutex
	var told []string
	w.Announce(func(tables []string) { mu.Lock(); told = append(told, tables...); mu.Unlock() })
	note := func(id string, after time.Duration) spec.HeldNote {
		return spec.HeldNote{Project: "acme", Machine: "box", Agent: "builder-2", ID: id, At: at.Add(after), From: "hub", Text: "take " + id}
	}
	second, first := note("send-2", time.Minute), note("send-1", 0)
	first.Ticket, first.Seen, first.Hold = "acme/app#7", "open", "30m0s"
	quiet := note("watch-3", 2*time.Minute)
	quiet.From, quiet.Quiet = "skein", true
	other, away := note("send-4", 0), note("send-5", 0)
	other.Agent, away.Machine = "hub", "other"
	for _, n := range []spec.HeldNote{second, first, quiet, other, away} {
		if err := w.HoldNote(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	again := first
	again.Text = "a second copy"
	if err := w.HoldNote(ctx, again); err != nil {
		t.Fatal(err)
	}
	marks := map[string]int64{}
	held := func(what string, want ...spec.HeldNote) {
		t.Helper()
		got, err := w.HeldNotes(ctx, "acme", "box", "builder-2")
		for i := range got {
			if m, ok := marks[got[i].ID]; ok && m != got[i].Seq || i > 0 && got[i].Seq <= got[i-1].Seq {
				t.Errorf("%s: %s's mark is %d, after %+v", what, got[i].ID, got[i].Seq, got[:i])
			}
			marks[got[i].ID], got[i].Seq = got[i].Seq, 0
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: builder-2's inbox is\n%+v (%v), want\n%+v", what, got, err, want)
		}
	}
	held("held", second, first, quiet)

	if err := w.HandNotes(ctx, "acme", "box", "builder-2", []string{"send-1", "send-2"}, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := w.HandNotes(ctx, "acme", "box", "builder-2", []string{"send-1"}, at.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	first.Handed, second.Handed = at.Add(time.Hour), at.Add(time.Hour)
	held("handed", second, first, quiet)

	if err := w.DropNotes(ctx, "acme", "box", "builder-2", []string{"send-1", "watch-3", "never"}); err != nil {
		t.Fatal(err)
	}
	held("dropped", second)
	if got, err := w.HeldNotes(ctx, "acme", "box", "hub"); err != nil || len(got) != 1 || got[0].Seq == 0 || got[0].ID != other.ID {
		t.Errorf("hub's inbox is %+v (%v), want only %+v", got, err, other)
	}

	bad := note("", 0)
	if err := w.HoldNote(ctx, bad); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a note with no id: %v, want ErrRefusedRow", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(told) != 9 || slices.ContainsFunc(told, func(s string) bool { return s != inboxTable }) {
		t.Errorf("the inbox's writes told %v, want inbox for each of 9 commits", told)
	}
}
