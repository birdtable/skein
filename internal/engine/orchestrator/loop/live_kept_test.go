package loop

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// countStand is a Stand that counts each read of a folder and says what
// dirty says of it: unread where nil.
type countStand struct {
	Stand
	reads map[string]int
	dirty map[string]*int
}

func (countStand) Dir(a plan.Agent) string { return "/agents/" + a.Name }
func (s countStand) Unsaved(_ context.Context, dir string, _ bool) (string, spec.Settled) {
	s.reads[dir]++
	d := s.dirty[dir]
	if d == nil {
		return "git status could not be read", spec.Settled{}
	}
	zero := 0
	if *d > 0 {
		return "1 file changed", spec.Settled{Dirty: d, Unpushed: &zero}
	}
	return "", spec.Settled{Dirty: d, Unpushed: &zero}
}

// A down on-demand agent's folder changes only by hand while no session runs
// in it, yet every round of the Engine's worker read it with git, one status
// a folder a round, most of a held fleet's CPU. A worker's rounds keep what
// they read of each folder, until the agent runs again or liveKeptFor has
// passed, so a change by hand is still read; a folder that could not be read
// is read again the next round. A crew that keeps nothing, a command's own
// plan, reads every time.
//
// What it costs when this fails: a fleet whose agents are all down spends a
// git status per agent per round, and a worker a fifth of a core.
func TestADownAgentsFolderIsReadOncePerRunAndKeptAWhile(t *testing.T) {
	t.Parallel()
	at := time.Unix(1_800_000_000, 0)
	now := at
	zero, one := 0, 1
	s := countStand{reads: map[string]int{}, dirty: map[string]*int{"/agents/clean": &zero, "/agents/dirty": &one}}
	agents := []plan.Agent{{Name: "clean", OnDemand: true}, {Name: "dirty", OnDemand: true}, {Name: "unread", OnDemand: true}}
	c := &Crew{Agents: agents, Stand: s, Lived: LiveKept{}, Now: func() time.Time { return now }}
	round := func(last time.Time) plan.World {
		w := plan.World{Sweep: plan.Sweep{Restart: true}, Observed: map[string]plan.Observed{}}
		c.observeLive(t.Context(), &w, liveHost{log: liveLog{at: last}})
		return w
	}
	for range 3 {
		w := round(at)
		if w.Observed["dirty"].Live != "1 file changed" || w.Observed["clean"].Live != "" {
			t.Fatalf("live: %+v", w.Observed)
		}
	}
	if s.reads["/agents/clean"] != 1 || s.reads["/agents/dirty"] != 1 || s.reads["/agents/unread"] != 3 {
		t.Errorf("three rounds read %v, want each read folder once and the unread one each round", s.reads)
	}

	round(at.Add(time.Minute)) // they ran again since
	if s.reads["/agents/clean"] != 2 {
		t.Errorf("a new run is read again: %v", s.reads)
	}
	now = now.Add(liveKeptFor)
	round(at.Add(time.Minute))
	if s.reads["/agents/clean"] != 3 {
		t.Errorf("past liveKeptFor it is read again: %v", s.reads)
	}

	c.Lived = nil
	round(at.Add(time.Minute))
	round(at.Add(time.Minute))
	if s.reads["/agents/clean"] != 5 {
		t.Errorf("a crew that keeps nothing reads every round: %v", s.reads)
	}
}
