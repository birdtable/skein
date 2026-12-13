package ledger

import (
	"context"
	"fmt"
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
// since, and what it costs does not grow with the ledger: a poll of a
// ledger of 20,000 lines allocates what one of 200 does.
//
// What it costs when this fails: the watch's 2 s poll copies the whole
// ledger each time, and the Engine's worker spends its CPU in GC.
func TestAReadPastTheHeldLinesCopiesOnlyTheLinesSince(t *testing.T) { //nolint:paralleltest // serial: AllocsPerRun refuses a parallel test
	allocs := map[int]float64{}
	for _, n := range []int{200, 20000} {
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
		allocs[n] = testing.AllocsPerRun(20, func() {
			if tail, _, _, err := e.LinesAfter(d, "acme", n+1); err != nil || len(tail) != 0 {
				t.Fatalf("nothing since: %d, %v", len(tail), err)
			}
		})
	}
	if allocs[20000] > allocs[200]+2 {
		t.Errorf("a poll of 20,000 lines allocates %.0f times, one of 200 %.0f", allocs[20000], allocs[200])
	}
}

// A read past more lines than the ledger holds says how many it holds and
// hands back none: the ledger was cut short, which the watch reads as a
// change.
func TestAReadPastTheEndSaysHowManyThereAre(t *testing.T) {
	t.Parallel()
	e, d := sealed(t, 3)
	tail, total, _, err := e.LinesAfter(d, "acme", 7)
	if err != nil || total != 3 || len(tail) != 0 {
		t.Errorf("past the end: %d since, %d in all, %v", len(tail), total, err)
	}
}

// BenchmarkAMinuteOfPolls is 60 s of the watch's 2 s ledger poll, 30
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
