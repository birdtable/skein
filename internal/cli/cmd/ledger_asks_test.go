package cmd

import (
	"slices"
	"sync/atomic"
	"testing"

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
