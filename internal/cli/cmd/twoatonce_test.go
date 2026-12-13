package cmd

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Two at once in the Engine's one worker: a person's up, handed to the
// worker as its Command, waits while the worker's own round holds the
// fleet's turn. That round starts builder; the Command, planned after it,
// reads builder running and is answered moved, and up's plan made again
// hands on nothing to start.
//
// What it costs when this fails: a round and a person's command land
// together and start one agent twice, two sessions on one conversation.
func TestARoundAndACommandStartAnAgentOnce(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	var (
		p     *project
		round sync.WaitGroup
		held  = make(chan struct{})
		once  sync.Once
	)
	p, door := engined(t, func() {
		once.Do(func() {
			release, _ := loop.Turn(context.Background(), "acme") // the worker's round, under way, before the first Command
			round.Go(func() {
				<-held
				if _, err := p.fake.Start(context.Background(), "acme", "builder", spec.Command{}); err != nil {
					t.Errorf("the round's start of builder: %v", err)
				}
				release()
			})
		})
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
	code := <-done
	round.Wait()
	if code != 0 {
		t.Errorf("up ended %d, want 0: what the round left of its plan is nothing", code)
	}
	if starts := p.starts(); len(starts) != 1 {
		t.Errorf("builder started %d times (%v), want once: by the round, and not again by the Command", len(starts), starts)
	}
	if len(door.sent) != 2 {
		t.Errorf("%d Commands sent, want up's two: its plan, and the plan made again after the round", len(door.sent))
	}
}
