package cmd

// DRAFT for the round lock's removal: fleetTurn is the in-process turn
// that replaces loop.Lock's file lock in the Engine's one worker. It runs
// against today's lock too, with fleetTurn as oneRound's Release.

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Two at once in the Engine's one worker: a person's up, handed to the
// worker as its Command, waits while the worker's own round holds the
// fleet's turn. That round starts builder; the Command, applied after it,
// reads builder running and starts it no second time.
//
// What it costs when this fails: a round and a person's command land
// together and start one agent twice, two sessions on one conversation.
func TestARoundAndACommandStartAnAgentOnce(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	var (
		p     *project
		round sync.WaitGroup
		held  = make(chan struct{})
	)
	p, door := engined(t, func() {
		release := fleetTurn(context.Background(), envDirs(t), "acme") // the worker's round, under way
		round.Add(1)
		go func() {
			defer round.Done()
			<-held
			if _, err := p.fake.Start(context.Background(), "acme", "builder", spec.Command{}); err != nil {
				t.Errorf("the round's start of builder: %v", err)
			}
			release()
		}()
	})
	done := make(chan int, 1)
	go func() {
		_, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
		done <- code
	}()
	// the Command waits on the round's turn: up has not ended
	select {
	case code := <-done:
		t.Fatalf("up ended (%d) while the worker's round held the turn", code)
	case <-time.After(2 * time.Second):
	}
	close(held)
	<-done
	round.Wait()
	if starts := p.starts(); len(starts) != 1 {
		t.Errorf("builder started %d times (%v), want once: by the round, and not again by the Command", len(starts), starts)
	}
	if len(door.sent) != 1 {
		t.Errorf("%d Commands sent, want up's", len(door.sent))
	}
}

// fleetTurn, until the turn is built: today's file lock, let go by its release.
func fleetTurn(ctx context.Context, d paths.Dirs, project string) func() {
	l := oneRound(ctx, d, project)
	return func() { _ = l.Release() }
}
