package cmd

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/plan"
)

// plantedExits is the system's notices as a test plants them, with each
// process it was handed.
type plantedExits struct {
	out chan spec.ProcExit
	mu  sync.Mutex
	got []spec.ProcExit
}

func (p *plantedExits) Exits() <-chan spec.ProcExit { return p.out }

func (p *plantedExits) Err() error { return nil }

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

// memoryReads is the machine's memory as a test sets it, counted: free is
// what is available, and the reads are taken by n.
type memoryReads struct {
	mu   sync.Mutex
	free int64
	n    int
}

func (m *memoryReads) read(string) spec.MachineInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.n++
	free := m.free
	return spec.MachineInfo{Available: &free, Disk: roomyDisk}
}

func (m *memoryReads) set(free int64) (reads int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	reads, m.free, m.n = m.n, free, 0
	return reads
}

// With no start waiting, a round woken by an agent's end reads no memory:
// nothing in it would act on the figure.
//
// What it costs when this fails: every event of every agent samples the
// machine, on a fleet that wants nothing of it.
func TestARoundWithNoStartWaitingReadsNoMemory(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	p := tenRunning(t)
	mem := &memoryReads{free: 32 << 30}
	swap(t, &MachineInfo, mem.read)
	_, asked, _ := eventRound(t, p, func(moves chan<- spec.Moved) {
		mem.set(32 << 30)
		moves <- spec.Moved{Project: "acme", Table: spec.MovedEvents, Agent: "a3", What: spec.SpoolTurnEnd}
	})
	if reads := mem.set(0); reads != 0 {
		t.Errorf("a round that asked the launcher %v and starts nothing read the machine's memory %d times", asked, reads)
	}
}

// A start held on memory is weighed again in the round another agent's end
// wakes, on memory read then: the agent that ended gave its own back.
//
// What it costs when this fails: a start waits up to the next poll of
// memory, or the safety round, for room that is there.
func TestAnAgentsEndWeighsMemoryAgainForAStartThatWaits(t *testing.T) { //nolint:paralleltest // serial: it swaps the package's seams
	p := newProject(t, strings.Replace(roomForOne, "cap = 1", "cap = 4", 1))
	p.worktree(t, "hub")
	p.worktree(t, "solo")
	mt, err := machine.ConfigPath(envDirs(t)) // where this system keeps it
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(mt), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mt, []byte("[memory]\navailable = \"6G\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mem := &memoryReads{free: 1 << 30}
	swap(t, &MachineInfo, mem.read)
	p.fake.Hold("acme", "solo")
	was := wholeRead(t, p)
	starts := func(made plan.Plan) bool {
		return slices.ContainsFunc(made.Actions, func(a plan.Action) bool { return a.Agent == "hub" && a.Starts() })
	}
	if made := plan.Make(t.Context(), was.World, was.guards(), was.Now()); starts(made) || !made.OnMemory() {
		t.Fatalf("hub is not held on memory, so the test proves nothing: %+v", made.Actions)
	}
	p.fake.Gone("acme", "solo")
	mem.set(32 << 30)
	_, made, release, ok := planAgents(t.Context(), was, []string{"solo"}, noTurn)
	if !ok {
		t.Fatal("the round read the whole fleet")
	}
	defer release()
	if !starts(made) {
		t.Errorf("solo ended and gave its memory back, and hub is not started: %+v", made.Actions)
	}
	if mem.set(0) == 0 {
		t.Error("the round started hub on memory it did not read")
	}
}
