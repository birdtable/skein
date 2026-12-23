package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/app/readings"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// workingIn is the agents m's report says work.
func workingIn(t *testing.T, m spec.EngineReadingPut) []string {
	t.Helper()
	var r StatusReport
	if len(m.Report) == 0 {
		return nil
	}
	if err := json.Unmarshal(m.Report, &r); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range r.Agents {
		if a.State == string(contract.Working) {
			out = append(out, a.Name)
		}
	}
	return out
}

func turn(agent, what string) spec.Moved {
	return spec.Moved{Project: "acme", Table: spec.MovedEvents, Agent: agent, What: what, At: time.Now()}
}

// The reading the Engine keeps says an agent works once its turn has begun,
// with no round run for it: over thirty turn starts of three idle agents the
// worker makes none, and the round another agent's turn end then wakes, which
// reads that agent alone, leaves the three working.
//
// What it costs when this fails: status calls an agent idle for up to
// 15 s after it was given work, and whoever looks gives it more; or a busy
// fleet is read again at every prompt.
func TestATurnsStartIsInTheKeptReadingWithNoRound(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	p := tenRunning(t)
	kept := &keptReadings{}
	swap(t, &EngineReadings, func(string) ReadingRows { return kept })
	last := func() spec.EngineReadingPut {
		kept.mu.Lock()
		defer kept.mu.Unlock()
		return kept.last
	}
	want := []string{"a3", "a4", "a5"}
	why, asked, _ := eventRound(t, p, func(moves chan<- spec.Moved) {
		read := last()
		if w := workingIn(t, read); len(w) != 0 {
			t.Errorf("before a turn begins, %v work", w)
		}
		for range 10 {
			for _, a := range want {
				moves <- turn(a, spec.SpoolTurnStart)
			}
		}
		for end := time.Now().Add(20 * time.Second); !slices.Equal(workingIn(t, last()), want); time.Sleep(5 * time.Millisecond) { //nolint:forbidigo // sleep-polls: a real worker's put, which signals nothing
			if time.Now().After(end) {
				t.Errorf("with turns begun the kept reading says %v work, want %v", workingIn(t, last()), want)
				break
			}
		}
		if at := last().At; !at.Equal(read.At) {
			t.Errorf("the reading's time moved from %s to %s, though no agent was read", read.At, at)
		}
		moves <- turn("a9", spec.SpoolTurnEnd)
	})
	if why != "changed: the session of a9, turn.end" || !slices.Equal(asked, []string{"state a9"}) {
		t.Errorf("the next round ran for %q and asked the launcher %v, want a9's turn end alone", why, asked)
	}
	if got := workingIn(t, last()); !slices.Equal(got, want) {
		t.Errorf("after a round of a9 alone the kept reading says %v work, want %v still", got, want)
	}
}

// A turn's start stays on the readings put after it until a round has read
// its agent since: one that began to read before the turn did may have
// missed it, and one of other agents has it as an older round read it. The
// turn's end drops it. What the agent waited for goes with the wait, and the
// rest of the reading, its time and world, is as it was.
//
// What it costs when this fails: a round that ends as a turn begins puts
// "idle" back, or an agent long done reads working for good.
func TestATurnsStartStaysUntilItsAgentIsReadAgain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var put []spec.EngineReadingPut
		b := &begunTurns{told: make(chan struct{}, 1), began: map[string]time.Time{}, put: func(_ context.Context, m spec.EngineReadingPut) { put = append(put, m) }}
		report := func() StatusReport {
			return StatusReport{Schema: 1, Project: "acme", Agents: []AgentStatus{
				{Name: "a1", State: string(contract.Idle), Note: "with you"},
				{Name: "a2", State: string(contract.WaitingOnYou), Needs: "question", Note: "input needed"}}}
		}
		round := func(from time.Time, of ...string) spec.EngineReadingPut {
			t.Helper()
			m := readings.Whole("acme", time.Now(), report(), map[string]int{"n": 1})
			b.whole(t.Context(), m, from, func(a string) bool { return len(of) == 0 || slices.Contains(of, a) })
			got := put[len(put)-1]
			if !got.At.Equal(m.At) || string(got.World) != string(m.World) {
				t.Errorf("put %s at %s, want the round's own world and time", got.World, got.At)
			}
			return got
		}
		is := func(what string, m spec.EngineReadingPut, want ...string) {
			t.Helper()
			if got := workingIn(t, m); !slices.Equal(got, want) {
				t.Errorf("%s: %v work, want %v", what, got, want)
			}
		}
		b.heard(turn("a1", spec.SpoolTurnStart), time.Now())
		b.again(t.Context())
		if len(put) != 0 {
			t.Fatalf("a turn before the first reading put %+v", put)
		}
		began := time.Now().Add(-time.Second)
		is("a round that began to read before the turn did", round(began), "a1")
		<-time.After(time.Second)
		is("a round of a2 alone", round(time.Now(), "a2"), "a1")
		is("a round that read a1 since", round(time.Now()))
		b.heard(turn("a2", spec.SpoolTurnStart), time.Now())
		b.again(t.Context())
		is("a waiting agent's turn", put[len(put)-1], "a2")
		var r StatusReport
		if err := json.Unmarshal(put[len(put)-1].Report, &r); err != nil {
			t.Fatal(err)
		}
		if a := r.Agents[1]; a.Needs != "" || a.Note != "" || a.Source != contract.SourceHook {
			t.Errorf("a2 works and still says what it waited for: %+v", a)
		}
		if a := r.Agents[0]; a.Note != "with you" {
			t.Errorf("a1, whose turn is not begun, lost its note: %+v", a)
		}
		b.heard(turn("a2", spec.SpoolTurnEnd), time.Now())
		is("its turn ended", round(began))
	})
}

// The stream's goroutine never waits on the Engine: while a put hangs, a
// hundred turns are taken at once, and one put says them all.
//
// What it costs when this fails: a slow Engine stops the worker hearing its
// events, the timers they put off fire, and rounds run for nothing.
func TestATurnsStartWaitsOnNoPut(t *testing.T) {
	t.Parallel()
	const limit = 10 * time.Second
	hang, puts := make(chan struct{}), make(chan spec.EngineReadingPut, 200)
	b := &begunTurns{told: make(chan struct{}, 1), began: map[string]time.Time{}, put: func(_ context.Context, m spec.EngineReadingPut) { puts <- m; <-hang }}
	r := StatusReport{Schema: 1, Project: "acme"}
	for i := range 100 {
		r.Agents = append(r.Agents, AgentStatus{Name: fmt.Sprintf("a%d", i), State: string(contract.Idle)})
	}
	go b.whole(t.Context(), readings.Whole("acme", time.Now(), r, struct{}{}), time.Now(), func(string) bool { return true })
	go b.Trigger(t.Context(), make(chan plan.Event))
	<-puts // the round's, which hangs
	heard := make(chan struct{})
	go func() {
		defer close(heard)
		for _, a := range r.Agents {
			b.heard(turn(a.Name, spec.SpoolTurnStart), time.Now())
		}
	}()
	select {
	case <-heard:
	case <-time.After(limit):
		t.Fatal("a turn's start waited on a put that hangs")
	}
	close(hang)
	for n := 1; ; n++ {
		select {
		case m := <-puts:
			if len(workingIn(t, m)) == len(r.Agents) {
				return
			}
			if n >= 2 {
				t.Fatalf("put %d says %d of %d agents work", n, len(workingIn(t, m)), len(r.Agents))
			}
		case <-time.After(limit):
			t.Fatal("no put says every agent works")
		}
	}
}
