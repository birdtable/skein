package cmd

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// plantedExits is the system's notices as a test plants them, with each
// process it was handed.
type plantedExits struct {
	out chan spec.ProcExit
	mu  sync.Mutex
	got []spec.ProcExit
}

func (p *plantedExits) Exits() <-chan spec.ProcExit { return p.out }

func (p *plantedExits) Watch(pid int, start string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.got = append(p.got, spec.ProcExit{PID: pid, Start: start})
	return true, nil
}

// An agent whose process ends is read at once, by the system's notice of
// it: no hook told of the end, and the safety round has not come. The round
// reads that agent and no other, and only an agent that runs in a process
// its binding names is watched.
//
// What it costs when this fails: an agent that crashed or was killed stays
// down, and holds its place under the cap, until the safety round.
func TestAnAgentsProcessEndIsActedOnWithNoSafetyRound(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	p := tenRunning(t)
	pid, start := 4242, "Tue Dec 22 08:00:00 2026"
	if err := bound.Write(t.Context(), envDirs(t), spec.Binding{Schema: bound.Schema, Project: "acme", Agent: "a3",
		SessionID: "11111111-1111-4111-8111-111111111113", PID: &pid, PIDStart: start, Source: "startup", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	exits := &plantedExits{out: make(chan spec.ProcExit)}
	swap(t, &ProcessEnds, func(context.Context) (spec.ExitWatch, error) { return exits, nil })
	its := spec.ProcExit{PID: pid, Start: start}
	why, asked, _ := eventRound(t, p, func(chan<- spec.Moved) {
		select {
		case exits.out <- its:
		case <-time.After(5 * time.Second):
			t.Error("nothing reads the notices of a process's end")
		}
	})
	if why != "changed: the process of a3 ended" {
		t.Errorf("the round after ran for %q", why)
	}
	if want := []string{"state a3"}; !slices.Equal(asked, want) {
		t.Errorf("a3's process ended, and the launcher was asked %v, want %v", asked, want)
	}
	if want := []spec.ProcExit{its}; !slices.Equal(exits.got, want) {
		t.Errorf("watched %v, want a3's process alone and once: %v", exits.got, want)
	}
}
