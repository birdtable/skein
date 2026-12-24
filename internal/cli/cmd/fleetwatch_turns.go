package cmd

// A turn's start moves nothing a round acts on, so none runs for it
// (plan.Reads), and the reading the Engine keeps would call the agent idle
// until the next. The worker words its own last reading again instead, with
// that agent working: no agent is read and no round runs.

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/app/readings"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// begunTurns are the turns begun since a worker's rounds last read their
// agents, and its last whole reading, which each is put on.
type begunTurns struct {
	put func(context.Context, spec.EngineReadingPut)
	// told holds one word that a turn began; those before it is taken are one.
	told chan struct{}

	// putting is held through a put, so an older reading never lands after a
	// newer one; mu is never held while the Engine is asked, so the stream's
	// goroutine does not wait on it.
	putting sync.Mutex
	mu      sync.Mutex
	last    spec.EngineReadingPut // as the round read it, no turn put on it
	began   map[string]time.Time
}

// newBegunTurns are project's, with no reading yet. They outlive the crew
// that opened with them (reread), so they hold none.
func newBegunTurns(state, project string) *begunTurns {
	return &begunTurns{told: make(chan struct{}, 1), began: map[string]time.Time{},
		put: func(ctx context.Context, m spec.EngineReadingPut) { putReading(ctx, state, project, m) }}
}

// heard takes a turn's start, and drops one whose turn or session has ended:
// the round that end wakes reads the agent. It asks nobody.
func (b *begunTurns) heard(m spec.Moved, at time.Time) {
	if m.Table != spec.MovedEvents || m.Agent == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	switch m.What {
	case spec.SpoolTurnStart:
		b.began[m.Agent] = at
		select {
		case b.told <- struct{}{}:
		default:
		}
	case spec.SpoolTurnEnd, spec.SpoolTurnError, spec.SpoolSessionEnd:
		delete(b.began, m.Agent)
	}
}

// Trigger puts the last reading again for each turn begun, until ctx ends.
// It is run as the worker's triggers are and wakes no round.
func (b *begunTurns) Trigger(ctx context.Context, _ chan<- plan.Event) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-b.told:
			b.again(ctx)
		}
	}
}

// again puts the last reading with the turns begun since, where there is one.
func (b *begunTurns) again(ctx context.Context) {
	b.putting.Lock()
	defer b.putting.Unlock()
	b.mu.Lock()
	m, changed := b.marked()
	b.mu.Unlock()
	if changed {
		b.put(ctx, m)
	}
}

// whole puts m, a round's reading begun at from, which read the agents read
// says. A turn begun after from may be in none of what it read, and an agent
// it did not read is as an older round had it, so those turns stay.
func (b *begunTurns) whole(ctx context.Context, m spec.EngineReadingPut, from time.Time, read func(agent string) bool) {
	b.putting.Lock()
	defer b.putting.Unlock()
	if m.Report != nil { // else it did not encode, and leaves the last as it was
		b.mu.Lock()
		b.last = m
		for agent, at := range b.began {
			if read(agent) && at.Before(from) {
				delete(b.began, agent)
			}
		}
		m, _ = b.marked()
		b.mu.Unlock()
	}
	b.put(ctx, m)
}

// marked is the last reading with each agent whose turn began working, and
// whether that changed it; b.mu is held.
func (b *begunTurns) marked() (_ spec.EngineReadingPut, changed bool) {
	m := b.last
	if m.Report == nil || len(b.began) == 0 {
		return m, false
	}
	var r StatusReport
	if err := json.Unmarshal(m.Report, &r); err != nil {
		return m, false
	}
	for i := range r.Agents {
		a := &r.Agents[i]
		if _, ok := b.began[a.Name]; !ok || a.State == string(contract.Working) {
			continue
		}
		if a.State == string(contract.WaitingOnYou) {
			a.Note = "" // what it waited for
		}
		a.State, a.Source, a.Why, a.Needs = string(contract.Working), contract.SourceHook, "", ""
		changed = true
	}
	if !changed {
		return m, false
	}
	m, err := readings.Again(m, r)
	return m, err == nil
}
