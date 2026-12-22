package plan

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A worker's round reads and plans before it takes the fleet's turn,
// and reads again in it only when a Command applied something
// meanwhile: a ledger line that is not a watch's, or a ledger cut short. Its
// own watch lines move nothing.
//
// What it costs when this fails: a round plans from a world a start under
// the lock has changed and starts the same agent twice, or reads
// twice every round and holds the lock as long as before.
func TestAMarkMovesOnlyWhenAnotherCommandApplied(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	d := paths.Dirs{State: dir}
	line := func(action string) {
		if err := ledger.Append(d, ledger.Line{Project: "acme", Agent: "builder", Action: action, Reason: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	book := ledgerOf(dir)
	line(ledger.Watch)
	m := MarkNow(book)
	if m.Moved() {
		t.Fatal("a mark moved with nothing written")
	}
	line(ledger.Watch)
	if m.Moved() {
		t.Error("a watch's own line moved the mark")
	}
	line(ledger.Started)
	if !m.Moved() {
		t.Error("another command's start did not move the mark")
	}
	m = MarkNow(book)
	testBook.Edit(d, func([]byte) []byte { return nil })
	if !m.Moved() {
		t.Error("a ledger cut short did not move the mark")
	}
}

// A world kept with its place in the ledger is still the fleet's after any
// line about an agent's notes, and is old after a start.
//
// What it costs when this fails: a send, whose own note is a line, reads the
// whole fleet live each time; or one plans from a world a start has changed.
func TestANotesLineLeavesAKeptWorldYoung(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	book := ledgerOf(dir)
	line := func(action string) {
		if err := ledger.Append(paths.Dirs{State: dir}, ledger.Line{Project: "acme", Agent: "builder", Action: action, Reason: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	line(ledger.Started)
	for _, note := range []string{ledger.Sent, ledger.OutOfChain, ledger.NoteLeft, ledger.Dropped, ledger.WithYou} {
		line(note)
		if MovedSince(book, 1, 0) {
			t.Errorf("a line %q made a kept world old", note)
		}
	}
	line(ledger.Started)
	if !MovedSince(book, 1, 0) {
		t.Error("a start after the notes left a kept world young")
	}
}

// Triggers that fire within the gap after a round are one round,
// run once the gap has passed: a fleet that writes runs.jsonl every second
// no longer runs rounds back to back, and the fleet's turn is free between
// them for the Commands the worker takes.
//
// What it costs when this fails: on a busy fleet the worker holds the
// fleet's turn nearly all the time, and every Command waits on it.
func TestTriggersWithinTheGapAreOneRound(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		trig := make(chan string, 4)
		rounds := make(chan string, 16)
		w := &Watcher{Floor: time.Hour, Gap: Gap,
			Triggers: []Trigger{func(ctx context.Context, ch chan<- Event) {
				for {
					select {
					case <-ctx.Done():
						return
					case why := <-trig:
						send(ctx, ch, Event{Why: why})
					}
				}
			}},
			Round: func(_ context.Context, wake Wake) (Plan, error) {
				why := wake.Why
				rounds <- why
				return Plan{}, nil
			}}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error)
		go func() { done <- w.Run(ctx) }()
		defer func() { cancel(); <-done }()
		next := func(what string) string {
			synctest.Wait()
			select {
			case why := <-rounds:
				return why
			default:
				t.Fatalf("no round at %s", what)
				return ""
			}
		}
		none := func(what string) {
			synctest.Wait()
			select {
			case why := <-rounds:
				t.Fatalf("a round (%s) %s", why, what)
			default:
			}
		}
		next("the start")
		trig <- "changed: runs.jsonl"
		synctest.Wait()
		trig <- "changed: runs.jsonl"
		trig <- "changed: skein.toml"
		pass(Gap - time.Second)
		none("ran inside the gap")
		pass(time.Second)
		if why := next("the gap's end"); why != "changed: runs.jsonl" {
			t.Errorf("the round after the gap ran for %q", why)
		}
		none("ran again for the triggers the gap took in")
	})
}
