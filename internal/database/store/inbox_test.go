//go:build cgo

package store

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The Host's inbox holds an agent's notes until its session takes them: a
// note is read back whole, by the mark each was given as it was held, the
// marks rising; a note held again by its id changes nothing and keeps its
// mark; a handed note keeps the first time it was handed; a note taken or
// dropped is no longer read, and its row stays with its text, when it went
// and, for a drop, why, its first mark kept; another agent's or machine's
// notes are not this agent's, and a note with no id, or let go at no time,
// is refused. Each write is told as a move of inbox.
//
// What it costs when this fails: a note reaches the session twice, never,
// or out of order, or a quiet one wakes the agent; or a held note is lost
// as the engine restarts, since the inbox is no longer a file; or a note
// taken or dropped leaves no record of what it said.
func TestTheInboxHoldsAnAgentsNotesUntilTheyAreTaken(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	var mu sync.Mutex
	var told []string
	w.Announce(func(moved []spec.Moved) {
		mu.Lock()
		defer mu.Unlock()
		for _, m := range moved {
			told = append(told, m.Table)
		}
	})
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

	if err := w.DropNotes(ctx, "acme", "box", "builder-2", spec.LetGo{IDs: []string{"watch-3", "never"}, At: at.Add(3 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := w.DropNotes(ctx, "acme", "box", "builder-2", spec.LetGo{IDs: []string{"send-1"}, At: at.Add(4 * time.Hour), Why: "withdrawn by hub"}); err != nil {
		t.Fatal(err)
	}
	if err := w.DropNotes(ctx, "acme", "box", "builder-2", spec.LetGo{IDs: []string{"send-1", "watch-3"}, At: at.Add(5 * time.Hour), Why: "again"}); err != nil {
		t.Fatal(err)
	}
	held("taken and dropped", second)
	for _, want := range []struct {
		id, text, why string
		taken         time.Time
	}{{"watch-3", "take watch-3", "", at.Add(3 * time.Hour)}, {"send-1", "take send-1", "withdrawn by hub", at.Add(4 * time.Hour)}} {
		var text string
		var why sql.NullString
		var taken sql.NullTime
		err := w.s.db.QueryRowContext(ctx, `SELECT "text", dropped_why, taken_at FROM inbox WHERE project = 'acme' AND machine = 'box' AND agent = 'builder-2' AND id = ?`,
			want.id).Scan(&text, &why, &taken)
		if err != nil || text != want.text || why.String != want.why || !taken.Time.Equal(want.taken) {
			t.Errorf("%s's row once let go: %q, %q, taken %v (%v); want %q, %q, taken %v", want.id, text, why.String, taken.Time, err, want.text, want.why, want.taken)
		}
	}
	if err := w.DropNotes(ctx, "acme", "box", "builder-2", spec.LetGo{IDs: []string{"send-2"}}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a take at no time: %v, want ErrRefusedRow", err)
	}
	if got, err := w.HeldNotes(ctx, "acme", "box", "hub"); err != nil || len(got) != 1 || got[0].Seq == 0 || got[0].ID != other.ID {
		t.Errorf("hub's inbox is %+v (%v), want only %+v", got, err, other)
	}

	bad := note("", 0)
	if err := w.HoldNote(ctx, bad); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a note with no id: %v, want ErrRefusedRow", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(told) != 11 || slices.ContainsFunc(told, func(s string) bool { return s != inboxTable }) {
		t.Errorf("the inbox's writes told %v, want inbox for each of 11 commits", told)
	}
}

// A note newly held is told as a move of the inbox that names its agent, and
// one held already as a move that names none.
//
// What it costs when this fails: the read an idle session holds for a note
// is not woken by one, or every idle session of the fleet is.
func TestANewlyHeldNoteIsToldAsItsAgents(t *testing.T) {
	t.Parallel()
	w, at := fleetWriter(t), at0(t)
	var mu sync.Mutex
	var told []spec.Moved
	w.Announce(func(moved []spec.Moved) {
		mu.Lock()
		defer mu.Unlock()
		told = append(told, moved...)
	})
	for _, n := range []struct{ agent, id string }{{"builder-2", "send-1"}, {"hub", "send-2"}, {"builder-2", "send-1"}} {
		if err := w.HoldNote(t.Context(), spec.HeldNote{Project: "acme", Machine: "box", Agent: n.agent, ID: n.id, At: at, From: "hub", Text: "take #12"}); err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []spec.Moved{{Table: inboxTable, Agent: "builder-2"}, {Table: inboxTable, Agent: "hub"}, {Table: inboxTable}}; !slices.Equal(told, want) {
		t.Errorf("the notes held were told as %+v, want %+v", told, want)
	}
}

// A fleet's held notes are read in one query, each agent's by mark, its
// taken notes left out and another machine's and another fleet's not read.
//
// What it costs when this fails: a read of the fleet's inboxes hands an
// agent a note it took, or one held for another, or the reads go back to
// one an agent.
func TestTheFleetsHeldNotesAreReadInOneQuery(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	for _, n := range []spec.HeldNote{
		{Project: "acme", Machine: "box", Agent: "hub", ID: "h-1", At: at, From: "builder", Text: "done"},
		{Project: "acme", Machine: "box", Agent: "builder", ID: "b-1", At: at, From: "hub", Text: "take #7"},
		{Project: "acme", Machine: "box", Agent: "builder", ID: "b-2", At: at, From: "hub", Text: "take #8"},
		{Project: "acme", Machine: "box", Agent: "builder", ID: "b-3", At: at, From: "hub", Text: "taken"},
		{Project: "acme", Machine: "other", Agent: "hub", ID: "o-1", At: at, From: "builder", Text: "elsewhere"},
	} {
		if err := w.HoldNote(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.DropNotes(ctx, "acme", "box", "builder", spec.LetGo{IDs: []string{"b-3"}, At: at}); err != nil {
		t.Fatal(err)
	}
	got, err := w.FleetHeldNotes(ctx, "acme", "box")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, n := range got {
		ids = append(ids, n.Agent+"/"+n.ID)
	}
	if want := "builder/b-1 builder/b-2 hub/h-1"; strings.Join(ids, " ") != want {
		t.Errorf("the fleet's held notes: %v, want %s", ids, want)
	}
}
