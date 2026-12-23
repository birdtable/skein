package cmd

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Two at once in the Engine's one worker: a person's up, handed to the
// worker as its Command, waits while the worker's own round holds the
// fleet's turn. That round starts builder; the Command, applied after it,
// reads builder running and starts it no second time. The fleet moved from
// the up's plan, so it is planned once more, and that Command finds builder
// running too.
//
// What it costs when this fails: a round and a person's command land
// together and start one agent twice, two sessions on one conversation.
func TestARoundAndACommandStartAnAgentOnce(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	var (
		p     *project
		round sync.WaitGroup
		held  = make(chan struct{})
	)
	rounds := 0
	p, door := engined(t, func() {
		if rounds++; rounds > 1 {
			return // builder runs, so the worker's rounds since have nobody to start
		}
		release, _ := loop.Turn(context.Background(), "acme") // the worker's round, under way
		round.Go(func() {
			<-held
			if _, err := p.fake.Start(context.Background(), "acme", "builder", spec.Command{}); err != nil {
				t.Errorf("the round's start of builder: %v", err)
			}
			release()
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
	if code := <-done; code != 0 {
		t.Errorf("up ended %d, want 0: builder runs", code)
	}
	round.Wait()
	if starts := p.starts(); len(starts) != 1 {
		t.Errorf("builder started %d times (%v), want once: by the round, and not again by the Command", len(starts), starts)
	}
	if len(door.sent) != 2 {
		t.Errorf("%d Commands sent, want up's and the one it planned once more", len(door.sent))
	}
}

// An up planned once more waits for the fleet's turn as the first did: with
// a round under way at each of its two Commands, the round starts the agent
// both plans would have, and the up starts nobody and is refused.
//
// What it costs when this fails: a person's fleet start, planned again while
// a round is at work, starts an agent the round is starting.
func TestAnUpPlannedOnceMoreWaitsForTheRoundsTurn(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	var (
		p     *project
		round sync.WaitGroup
		took  atomic.Int32
		ended = make(chan struct{}, 1) // a Command the worker is done with
	)
	order := []string{"hub", "builder"} // who each round starts
	p, door := enginedOver(t, fmt.Sprintf(twoAgents, 2), func() {
		select { // the Command before this one
		case <-ended:
		default:
		}
		who := order[min(int(took.Add(1)), len(order))-1]
		release, _ := loop.Turn(context.Background(), "acme")
		round.Go(func() {
			select {
			case <-ended:
				t.Errorf("a Command ended while the round that starts %s held the turn", who)
			case <-time.After(time.Second):
			}
			if _, err := p.fake.Start(context.Background(), "acme", who, spec.Command{}); err != nil {
				t.Errorf("the round's start of %s: %v", who, err)
			}
			p.session(t, map[string]string{who: "idle"})
			release()
		})
	})
	do := door.applied
	door.applied = func(c spec.EngineCommand) (spec.EngineApplied, bool) {
		a, done := do(c)
		ended <- struct{}{}
		return a, done
	}
	p.worktree(t, "hub")
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	round.Wait()
	if starts := p.starts(); code != ending.Code(ending.NotReady) || !slices.Equal(starts, order) || ups(door) != 2 {
		t.Errorf("exit %d, started %v by %d Commands, want not ready, %v by the rounds alone, and 2\n%s", code, starts, ups(door), order, out)
	}
}
