package loop

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/holdfake"
	"github.com/birdtable/skein/internal/plan"
)

// stand is a Stand whose worktree holds unsaved, and which keeps what it
// was told to do. What a test does not reach is left unbuilt.
type stand struct {
	Stand
	unsaved string
	done    []string
	found   []string // what was kept of each reading
	settled spec.Settled
}

func (s *stand) Unsaved(context.Context, string, bool) (string, spec.Settled) {
	return s.unsaved, s.settled
}
func (s *stand) Found(_ context.Context, agent, why string, _ spec.Settled) {
	s.found = append(s.found, agent+": "+why)
}
func (*stand) Delivered(string, Request) bool                              { return true }
func (*stand) Live(context.Context, string, string) (contract.State, bool) { return "", false }
func (s *stand) Log(_ context.Context, _ string, _ Event, reason string, _ *int) {
	s.done = append(s.done, "log "+reason)
}
func (s *stand) Refuse(context.Context, string, Request) { s.done = append(s.done, "refuse") }
func (s *stand) Clear(context.Context, string)           { s.done = append(s.done, "clear") }
func (s *stand) Rebind(context.Context, string, string)  { s.done = append(s.done, "rebind") }
func (*stand) Change(string, ...any)                     {}
func (*stand) Attn(string)                               {}
func (s *stand) Retire(_ context.Context, _ spec.Handle, p spec.Settled) error {
	if p.StoodDown {
		s.done = append(s.done, "retire")
	}
	return nil
}
func (s *stand) Prune(context.Context, Stopping, bool) { s.done = append(s.done, "prune") }

// closes is a launcher that counts its closes.
type closes struct {
	spec.Launcher
	n int
}

func (c *closes) Close(context.Context, spec.Handle, time.Duration) error { c.n++; return nil }

// A settled stand-down closes only a clean, pushed tree (R3): an unsaved
// one is refused and left running, and a clean one is closed, retired and
// pruned.
//
// What it costs when this fails: a session is closed over work no remote
// holds.
func TestAStopClosesOnlyACleanTree(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		unsaved string
		closed  int
		done    []string
	}{
		{"1 path not committed", 0, []string{"log refused stop: 1 path not committed", "refuse"}},
		{"", 1, []string{"rebind", "clear", "log closed: stood down clean", "retire", "prune"}},
	} {
		s, l := &stand{unsaved: c.unsaved}, &closes{}
		fl := &Crew{Stand: s, Launcher: l, World: plan.World{Observed: map[string]plan.Observed{"builder": {Held: true, State: contract.Idle}}}}
		out := fl.CloseStopped(t.Context(), Stopping{Name: "builder"})
		if out.Unsaved != (c.unsaved != "") {
			t.Errorf("unsaved %q: %+v", c.unsaved, out)
		}
		if out.Closed != (c.closed == 1) || l.n != c.closed || !slices.Equal(s.done, c.done) {
			t.Errorf("unsaved %q: %+v, %d closes, did %q", c.unsaved, out, l.n, s.done)
		}
		if want := []string{"builder: " + c.unsaved}; !slices.Equal(s.found, want) {
			t.Errorf("unsaved %q: its row was told %q, want what the stop read, once", c.unsaved, s.found)
		}
	}
}

// A refusal says whether the work was unsaved or could not be read: a count
// not read is unread, never 0, but changed paths are unsaved whatever the
// commits are (R5).
//
// What it costs when this fails: a person told of unsaved work looks for it
// in a tree git could not read.
func TestARefusedStopTellsUnreadWorkFromUnsaved(t *testing.T) {
	t.Parallel()
	none, two := 0, 2
	for _, c := range []struct {
		name      string
		settled   spec.Settled
		unchecked bool
	}{
		{"changed and unpushed", spec.Settled{Dirty: &two, Unpushed: &two}, false},
		{"changed, commits unread", spec.Settled{Dirty: &two}, false},
		{"unpushed alone", spec.Settled{Dirty: &none, Unpushed: &two}, false},
		{"commits unread", spec.Settled{Dirty: &none}, true},
		{"nothing read", spec.Settled{}, true},
	} {
		fl := &Crew{Stand: &stand{unsaved: "why", settled: c.settled}, Launcher: &closes{}}
		if out := fl.CloseStopped(t.Context(), Stopping{Name: "builder"}); !out.Unsaved || out.Unchecked != c.unchecked {
			t.Errorf("%s: %+v, want unchecked %v", c.name, out, c.unchecked)
		}
	}
}

// A round leaves an agent nobody asked for off, on demand and not asleep, and
// the start of the fleet plans it as one to start.
//
// What it costs when this fails: the start of one agent has the next round
// start them all, or the fleet's start leaves one off.
func TestARoundLeavesAnAgentNobodyAskedForOff(t *testing.T) {
	t.Parallel()
	rows := &oneHold{rows: &holdfake.Holds{}}
	if err := rows.Holds().HoldNotAsked(t.Context(), []string{"builder"}, "start", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name               string
		releases, watching bool
		off                bool
	}{
		{"a round", true, true, true},
		{"a plan of one agent", false, false, true},
		{"the fleet's start", true, false, false},
	} {
		// SweepOnly another agent: no note of builder's is counted here
		crew := &Crew{Stand: rows, Agents: []plan.Agent{{Name: "builder"}}, Releases: c.releases, Watching: c.watching, SweepOnly: "hub"}
		if err := crew.HoldStopped(t.Context()); err != nil {
			t.Fatal(err)
		}
		if a := crew.Agents[0]; a.OnDemand != c.off || a.Asleep || a.Stopped != "" {
			t.Errorf("%s: on demand %v, asleep %v, stopped %q, want on demand %v alone", c.name, a.OnDemand, a.Asleep, a.Stopped, c.off)
		}
	}
}
