package watch

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	box "github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// inbox keeps the notes posted to it as the fleet's does: a note of an id
// it holds already changes nothing, and one with no id is a note of its own.
type inbox struct {
	notes []spec.InboxNote
	to    []string // each note's agent
}

func (b *inbox) post(_ context.Context, _ paths.Dirs, _, agent string, n spec.InboxNote) error {
	if n.ID != "" && slices.ContainsFunc(b.notes, func(h spec.InboxNote) bool { return h.ID == n.ID }) {
		return nil
	}
	b.notes, b.to = append(b.notes, n), append(b.to, agent)
	return nil
}

// climbRound is one round, at now, over builder-2 whose warning began at
// past (zero: its context was read and is under it), or whose context, or
// whose rise alone, the round did not read.
func climbRound(t *testing.T, d Deps, now, past time.Time, unread string) error {
	t.Helper()
	a := Agent{Name: "builder-2", State: contract.Working}
	switch unread {
	case "context":
		a.ContextUnread = true
	case "rise":
		a.RiseUnread = true
	default:
		a.ContextPast, a.WarnShare, a.PastShare, a.ContextWords = past, 80, true, "context 270,000 of 300,000"
	}
	d.Now = func() time.Time { return now }
	d.ContextUnread = map[string]bool{"builder-2": a.ClimbUnread()}
	_, err := Round(context.Background(), "acme", Assess(a, nil, now, Defaults), d)
	return err
}

// A round that did not read an agent's context finds no warning of it, and
// that says nothing of the climb: the note already sent stays open, and the
// next round that reads it tells no one again. A context read and under its
// warning, as after a compaction, ends the climb, and the next is told.
//
// What it costs when this fails: one slow read of a transcript, and an agent
// and its lead are told the same climb twice.
func TestAContextARoundDidNotReadEndsNoClimb(t *testing.T) {
	t.Parallel()
	b := &inbox{}
	d := Deps{Notices: rows(), Dirs: paths.Dirs{State: isolate.TempDir(t)}, Post: b.post}
	for i, unread := range []string{"", "context", "", "rise", ""} {
		if err := climbRound(t, d, t0.Add(time.Duration(i)*time.Second), t0, unread); err != nil {
			t.Fatal(err)
		}
	}
	if len(b.notes) != 1 {
		t.Fatalf("one climb, with rounds that did not read its context or its rise, posted %d notes, want 1: %+v", len(b.notes), b.notes)
	}
	// read and under its warning: the climb has ended, so its row closes
	if err := climbRound(t, d, t0.Add(3*time.Minute), time.Time{}, ""); err != nil {
		t.Fatal(err)
	}
	if open, err := d.Notices.OpenNotices(context.Background(), "acme"); err != nil || len(open) != 0 {
		t.Errorf("after a compaction the climb's rows are still open: %+v %v", open, err)
	}
	if err := climbRound(t, d, t0.Add(10*time.Minute), t0.Add(9*time.Minute), ""); err != nil {
		t.Fatal(err)
	}
	if len(b.notes) != 2 {
		t.Errorf("the next climb: %d notes in all, want 2: %+v", len(b.notes), b.notes)
	}
}

// losesSent is notices that fail the first write of a row as sent, as an
// Engine that does not answer in time after the note was posted.
type losesSent struct {
	spec.Notices
	lost bool
}

func (l *losesSent) PutNotice(ctx context.Context, n spec.Notice) error {
	if !l.lost && n.State == spec.NoticeSent {
		l.lost = true
		return errors.New("skein-engine did not answer")
	}
	return l.Notices.PutNotice(ctx, n)
}

// A note posted whose row could not then be written as sent is sent again by
// the next round, as the note it was: the inbox holds it once.
func TestANoteWhoseRowWasNotWrittenIsHeldOnce(t *testing.T) {
	t.Parallel()
	b := &inbox{}
	store := &losesSent{Notices: rows()}
	d := Deps{Notices: store, Dirs: paths.Dirs{State: isolate.TempDir(t)}, Post: b.post}
	if err := climbRound(t, d, t0, t0, ""); err == nil || !store.lost {
		t.Fatalf("the first round's row was written: %v", err)
	}
	// later than a stored time's precision, so the round's clock is not the row's
	if err := climbRound(t, d, t0.Add(time.Minute), t0, ""); err != nil {
		t.Fatal(err)
	}
	if len(b.notes) != 1 {
		t.Errorf("posted again after a lost write: the inbox holds %d notes, want 1: %+v", len(b.notes), b.notes)
	}
}

// Only a running session has a context that grows: one held, parked, exited or
// never started has nothing to write before a compaction, and its lead is not
// woken for a count that never moves.
//
// What it costs when this fails: a lead is woken for an agent stopped days ago.
func TestOnlyARunningSessionIsWarnedOfItsContext(t *testing.T) {
	t.Parallel()
	for _, s := range append(contract.All(), contract.Unknown) {
		a := Agent{Name: "builder-2", Parent: "hub", State: s, ContextPast: t0, WarnShare: 80, PastShare: true, ContextWords: "context 270,000 of 300,000"}
		got := 0
		for _, f := range Assess(a, nil, t0, Defaults) {
			if f.Kind == ContextNear {
				got++
			}
		}
		if want := map[bool]int{true: 1}[s.Running()]; got != want {
			t.Errorf("%s with a high count: %d context warnings, want %d", s, got, want)
		}
	}
}

// A delivery is every note held, in one reminder. A note that an agent is
// near its context limit goes first in it: whoever reads it, the agent or its
// lead, has minutes, and the notes held before it can wait that long.
//
// What it costs when this fails: a lead reads a batch of older notes, and the
// report it should have asked for is lost to a compaction.
func TestANoteOfANearFullContextIsDeliveredFirst(t *testing.T) {
	t.Parallel()
	b := &inbox{notes: []spec.InboxNote{
		{ID: "1", At: t0, From: "builder-1", Text: "builder-1's runs were red"},
		{ID: "2", At: t0, From: "hub", Text: "read what I sent on builder-2 near its context limit"},
	}}
	d := Deps{Notices: rows(), Dirs: paths.Dirs{State: isolate.TempDir(t)}, Post: b.post}
	if err := climbRound(t, d, t0.Add(5*time.Minute), t0, ""); err != nil {
		t.Fatal(err)
	}
	var held []box.Note
	for _, n := range b.notes {
		held = append(held, box.Note{ID: n.ID, At: n.At, From: n.From, Text: n.Text})
	}
	lines := strings.Split(strings.TrimSpace(box.Wake(held)), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], "): builder-2 near its context limit") ||
		!strings.Contains(lines[1], "builder-1's runs") || !strings.Contains(lines[2], "read what I sent") {
		t.Errorf("the context note goes first, the others keep their order:\n%s", strings.Join(lines, "\n"))
	}
	if held[0].ID != "1" {
		t.Errorf("the held notes themselves are left as they were: %+v", held)
	}
}
