package cmd

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/birdtable/skein/internal/facts/derived"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// keptReadings is the Engine's keeping of the fleet's readings, in memory:
// the last whole put, handed back as a young reading.
type keptReadings struct {
	mu   sync.Mutex
	last spec.EngineReadingPut
}

func (k *keptReadings) PutReading(_ context.Context, m spec.EngineReadingPut) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(m.Report) > 0 {
		k.last = m
	}
	return nil
}

func (k *keptReadings) Reading(context.Context, string) (spec.EngineReading, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.last.Report) == 0 {
		return spec.EngineReading{None: true}, nil
	}
	return spec.EngineReading{At: k.last.At, Report: k.last.Report, World: k.last.World}, nil
}

// A status, in a process of its own, takes its index of the ledger from the
// world the Engine's worker kept with its reading, and asks the ledger only
// past it: the queued marks it reads (observe.MarkQueued) come from the
// index, never from every line.
//
// What it costs when this fails: each skein status asks skein-engine for the
// fleet's whole history, so its cost grows with every day the fleet keeps
// (e2e's budget run: 3.7 times from 1 day to 7).
func TestAStatusAsksTheLedgerNothingWhole(t *testing.T) { //nolint:paralleltest // serial: it swaps the binary's Book, EngineReadings and con.DryRun()
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	var worker atomic.Bool
	var whole, past atomic.Int64
	t.Cleanup(derived.Register())
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	readings := &keptReadings{}
	swap(t, &EngineReadings, func(string) ReadingRows { return readings })
	ledger.Use(pasting{kept, &worker, &whole, &past})
	t.Cleanup(func() { ledger.Use(kept) })
	dryRun(t, false)
	keptRound(t, p, &worker)
	if r, _ := readings.Reading(context.Background(), "acme"); r.None {
		t.Fatal("the worker's round put no reading")
	}
	_, line, code := readStatusKept(context.Background(), envDirs(t), p.file)
	if code != 0 {
		t.Fatalf("status: exit %d (%v)", code, line)
	}
	if n := whole.Load(); n != 0 || past.Load() == 0 {
		t.Errorf("status read the whole ledger %d times and asked past the worker's place %d times; want none whole (%v)", n, past.Load(), line)
	}
}
