package plan

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
)

// A worker's round reads and plans before it takes the fleet's turn,
// and reads again in it only when a Command applied something
// meanwhile: a ledger line that is not a watch's, a ledger cut short, or a
// change of the holds' file. Its own watch lines move nothing.
//
// What it costs when this fails: a round plans from a world a start under
// the lock has changed and starts the same agent twice, or reads
// twice every round and holds the lock as long as before.
func TestAMarkMovesOnlyWhenAnotherCommandApplied(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	runs, holds := filepath.Join(dir, "runs.jsonl"), filepath.Join(dir, "stopped.json")
	line := func(action string) {
		b, _ := json.Marshal(ledger.Line{Schema: ledger.Schema, Project: "acme", Agent: "builder", Action: action, Reason: "x"})
		f, err := os.OpenFile(runs, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
	}
	book := fileOf(dir)
	line(ledger.Watch)
	m := MarkNow(book, holds)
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
	m = MarkNow(book, holds)
	if err := os.WriteFile(holds, []byte(`{"builder":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !m.Moved() {
		t.Error("a hold written did not move the mark")
	}
	m = MarkNow(book, holds)
	if err := os.WriteFile(runs, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !m.Moved() {
		t.Error("a ledger cut short did not move the mark")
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
			Triggers: []Trigger{func(ctx context.Context, ch chan<- string) {
				for {
					select {
					case <-ctx.Done():
						return
					case why := <-trig:
						send(ctx, ch, why)
					}
				}
			}},
			Round: func(_ context.Context, why string) (Plan, error) {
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
