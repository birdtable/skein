package cmd

import (
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/derived"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// picking is pasting, a read of a pick's lines alone answered too, as the
// Engine's book answers it: such an ask is no read of every line.
type picking struct{ pasting }

func (c picking) LinesPick(d paths.Dirs, project string, pick spec.LedgerPick) ([]ledger.Line, int, error) {
	lines, bad, err := c.Memory.Lines(d, project)
	return slices.DeleteFunc(slices.Clone(lines), func(l ledger.Line) bool {
		return l.At.Before(pick.Since) || len(pick.Actions) > 0 && !slices.Contains(pick.Actions, l.Action)
	}), bad, err
}

// asksAfterARound is how often run, a command in a process of its own, its
// index of the ledger cold, read every line of the ledger and how often it
// asked past a place, over a fleet whose worker kept a round's world. meanwhile
// runs between the two, its asks not counted.
func asksAfterARound(t *testing.T, meanwhile func(*project), run func(*project) int) (whole, past int64) {
	t.Helper()
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	var worker atomic.Bool
	var wholes, pasts atomic.Int64
	t.Cleanup(derived.Register())
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	ledger.Use(picking{pasting{kept, &worker, &wholes, &pasts}})
	t.Cleanup(func() { ledger.Use(kept) })
	dryRun(t, false)
	keptRound(t, p, &worker)
	if meanwhile != nil {
		meanwhile(p)
	}
	wholes.Store(0)
	pasts.Store(0)
	dryRun(t, true)
	out, _ := capture(t, func() int { return run(p) })
	if wholes.Load()+pasts.Load() == 0 {
		t.Fatalf("the command never asked for the ledger:\n%s", out)
	}
	return wholes.Load(), pasts.Load()
}

// A command that reads a fleet's status starts its index of the ledger from
// the one the Engine's worker kept, as a send does: it asks only past it.
//
// What it costs when this fails: each status, report and doctor a person or
// an agent runs has the Engine send the fleet's whole history, and its cost
// grows with every day the fleet keeps.
func TestAStatusReadStartsFromTheWorkersIndex(t *testing.T) { //nolint:paralleltest // serial: it swaps the binary's Book and con.DryRun()
	for name, run := range map[string]func(*project) int{ //nolint:paralleltest // serial: as above
		"status": func(p *project) int { return Status(envDirs(t), StatusOptions{File: p.file}) },
		"report": func(p *project) int { return MorningReport(envDirs(t), ReportOptions{File: p.file}) },
		"doctor": func(p *project) int { return Doctor(DoctorOptions{File: p.file}) },
	} {
		t.Run(name, func(t *testing.T) {
			if whole, past := asksAfterARound(t, nil, run); whole != 0 {
				t.Errorf("%s read the whole ledger %d times and asked past a place %d times, want none whole", name, whole, past)
			}
		})
	}
}

// A command that reads the fleet live asks for the ledger once: whatever
// reads it in that read, the marks, the ends, the live marks and the status,
// reads the one answer.
//
// What it costs when this fails: each stop, park and plan asks the Engine for
// the ledger four times, each a query there, for lines it was just handed.
func TestAFleetsReadAsksTheLedgerOnce(t *testing.T) { //nolint:paralleltest // serial: it swaps the binary's Book and con.DryRun()
	for name, run := range map[string]func(*project) int{ //nolint:paralleltest // serial: as above
		"stop":       func(p *project) int { return Stop(StopOptions{File: p.file, Name: "builder", Wait: time.Second}) },
		"stop --all": func(p *project) int { return Stop(StopOptions{File: p.file, All: true, Wait: time.Second}) },
		"park": func(p *project) int {
			return Park(t.Context(), ParkOptions{File: p.file, Name: "builder", Wait: time.Second})
		},
		"plan": func(p *project) int { return Plan(envDirs(t), PlanOptions{File: p.file}) },
	} {
		t.Run(name, func(t *testing.T) {
			if whole, past := asksAfterARound(t, nil, run); whole != 0 || past != 1 {
				t.Errorf("%s read the whole ledger %d times and asked past a place %d times, want none and once", name, whole, past)
			}
		})
	}
}

// A world kept with no index, a worker's first, is judged by one ask past
// its place: where the ledger did not move that is all, and where it did the
// fleet is read live, from one read of every line that all its readers share.
//
// What it costs when this fails: a command asks for the fleet's whole
// history to learn that nothing moved, or once for each of its readers.
func TestAWorldWithNoIndexIsJudgedByOneSmallAsk(t *testing.T) { //nolint:paralleltest // serial: as above
	start := func(p *project) int { return Start(StartOptions{File: p.file, Name: "builder"}) }
	for name, c := range map[string]struct { //nolint:paralleltest // serial: as above
		moved bool
		whole int64
	}{
		"still": {},
		"moved": {moved: true, whole: 1},
	} {
		t.Run(name, func(t *testing.T) {
			whole, past := asksAfterARound(t, func(*project) {
				s, err := loop.Kept(envDirs(t), "acme")
				if err != nil {
					t.Fatal(err)
				}
				s.Index = nil
				m, err := spec.WiredMeasures(envDirs(t).Cache)
				if err != nil {
					t.Fatal(err)
				}
				if err := m.KeepMeasure("acme", "observed.json", s); err != nil {
					t.Fatal(err)
				}
				if c.moved {
					if err := ledger.Append(envDirs(t), ledger.Line{Project: "acme", At: time.Now(), Agent: "builder", Action: ledger.Closed, Reason: "a command since"}); err != nil {
						t.Fatal(err)
					}
				}
			}, start)
			if whole != c.whole || past != 1 {
				t.Errorf("a start read the whole ledger %d times and asked past a place %d times, want %d and once", whole, past, c.whole)
			}
		})
	}
}
