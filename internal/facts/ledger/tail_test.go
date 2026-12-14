package ledger

import (
	"context"
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// sealed is a fake engine holding n lines of acme on box.
func sealed(t testing.TB, n int) (*Engine, paths.Dirs) {
	t.Helper()
	f := &fakeEngine{}
	e, _ := engineBook(f)
	d := paths.Dirs{State: isolate.TempDir(t)}
	at := time.Date(2026, 12, 13, 21, 0, 0, 0, time.UTC)
	for i := range n {
		l := Line{Schema: Schema, At: at, Project: "acme", Agent: "builder-2", Action: Watch, Reason: fmt.Sprintf("round %d", i)}
		if err := e.Add(context.Background(), d, l); err != nil {
			t.Fatal(err)
		}
	}
	return e, d
}

// A read past the lines a poll already holds hands back only the lines
// since, and the bytes it allocates do not grow with the ledger: a poll of
// a ledger of 2,000 lines allocates about what one of 100 does, where a
// copy of every line was 20 times as much. Bytes, not a count: a copy of
// every line is one allocation however long the ledger, and the race
// detector adds a few of its own.
//
// What it costs when this fails: the Engine's worker's 2 s ledger poll
// copies the whole ledger each time, and the worker spends its CPU in GC.
func TestAReadPastTheHeldLinesCopiesOnlyTheLinesSince(t *testing.T) { //nolint:paralleltest // serial: it reads the process's allocated bytes, which a test beside it would add to
	allocated := map[int]uint64{}
	for _, n := range []int{100, 2000} {
		e, d := sealed(t, n)
		if _, total, _, err := e.LinesAfter(d, "acme", 0); err != nil || total != n {
			t.Fatalf("%d lines: read %d, %v", n, total, err)
		}
		if err := e.Add(context.Background(), d, Line{Schema: Schema, At: time.Now(), Project: "acme", Agent: "hub", Action: Started}); err != nil {
			t.Fatal(err)
		}
		tail, total, bad, err := e.LinesAfter(d, "acme", n)
		if err != nil || total != n+1 || bad != 0 || len(tail) != 1 || tail[0].Agent != "hub" {
			t.Fatalf("%d lines, one added: %d since, %d in all, %d bad, %v", n, len(tail), total, bad, err)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for range 20 {
			if tail, _, _, err := e.LinesAfter(d, "acme", n+1); err != nil || len(tail) != 0 {
				t.Fatalf("nothing since: %d, %v", len(tail), err)
			}
		}
		runtime.ReadMemStats(&after)
		allocated[n] = after.TotalAlloc - before.TotalAlloc
	}
	if allocated[2000] > 2*allocated[100]+64<<10 {
		t.Errorf("20 polls of 2,000 lines allocate %d bytes, of 100 lines %d", allocated[2000], allocated[100])
	}
}

// A read past more lines than the ledger holds says how many it holds and
// hands back none: the ledger was cut short, which the poll reads as a
// change.
func TestAReadPastTheEndSaysHowManyThereAre(t *testing.T) {
	t.Parallel()
	e, d := sealed(t, 3)
	tail, total, _, err := e.LinesAfter(d, "acme", 7)
	if err != nil || total != 3 || len(tail) != 0 {
		t.Errorf("past the end: %d since, %d in all, %v", len(tail), total, err)
	}
}

// BenchmarkAMinuteOfPolls is 60 s of the Engine's worker's 2 s ledger poll, 30
// reads, over a ledger of 10,000 lines that one line joins between polls:
// "whole" as the poll read it before, every line copied and converted each
// time, "tail" as it reads now, the lines since alone.
func BenchmarkAMinuteOfPolls(b *testing.B) {
	for _, way := range []string{"whole", "tail"} {
		b.Run(way, func(b *testing.B) {
			e, d := sealed(b, 10000)
			held := 10000
			b.ReportAllocs()
			for b.Loop() {
				for range 30 {
					if err := e.Add(context.Background(), d, Line{Schema: Schema, At: time.Now(), Project: "acme", Agent: "hub", Action: Watch}); err != nil {
						b.Fatal(err)
					}
					if way == "whole" {
						lines, _, err := e.Lines(d, "acme")
						if err != nil {
							b.Fatal(err)
						}
						out := make([]Line, len(lines))
						for i, l := range lines {
							out[i] = Line{At: l.At, Project: l.Project, Agent: l.Agent, Action: l.Action, Reason: l.Reason}
						}
						held = len(out)
						continue
					}
					_, total, _, err := e.LinesAfter(d, "acme", held)
					if err != nil {
						b.Fatal(err)
					}
					held = total
				}
			}
		})
	}
}
