package agentmarks

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var at = time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC) //nolint:gochecknoglobals // the time the tests' marks are given about

func sight(state, session string, at time.Time) Mark {
	return Sight(spec.AgentState{State: state, Session: session, Machine: "box", Launcher: "tmux", Since: at, Seen: at})
}

// The same marks make the same row in any order and however often each is
// given, and a second time is said to change nothing.
//
// What it costs when this fails: a hook's event sent again, or late, leaves
// an agent stopped while it runs.
func TestTheRowIsTheSameInAnyOrder(t *testing.T) {
	t.Parallel()
	start, _ := OfEvent(spec.SpoolEvent{ID: "e1", TS: at.Add(2 * time.Minute), Kind: spec.SpoolSessionStart, Src: spec.SrcHook, Project: "acme", Agent: "hub", Session: "s2", Machine: "box"})
	marks := []Mark{sight(spec.AgentRunning, "s1", at), Exit("s1", at.Add(time.Minute)), start, Exit("s1", at.Add(3*time.Minute))}
	for seed := range uint64(24) {
		r := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // a made-up order, the same for a seed
		var a Marks
		for _, i := range r.Perm(len(marks)) {
			if !a.Add(marks[i]) || a.Add(marks[i]) {
				t.Fatalf("seed %d: mark %d was not taken once", seed, i)
			}
		}
		row, ok := a.Row()
		if !ok || row.State != spec.AgentRunning || row.Session != "s2" || !row.Since.Equal(at.Add(2*time.Minute)) {
			t.Errorf("seed %d: %+v %v, want running in s2 since its start", seed, row, ok)
		}
	}
}

// Marks past the most one agent keeps are folded, and the row they make is
// the one they made; a copy taken before is as it was.
//
// What it costs when this fails: an agent that has run for weeks reads by
// its oldest marks alone.
func TestMarksPastTheMostKeptFoldIntoOne(t *testing.T) {
	t.Parallel()
	a := From(&spec.AgentState{State: spec.AgentRunning, Session: "s", Machine: "box", Launcher: "tmux", Since: at, Seen: at})
	before := a.Clone()
	last := at
	for i := range 3 * maxMarks {
		last = at.Add(time.Duration(i+1) * time.Minute)
		a.Add(Exit(fmt.Sprint("other-", i), last))
	}
	a.Add(Exit("s", last.Add(time.Minute)))
	if len(a.marks) > maxMarks {
		t.Errorf("%d marks are kept, want at most %d", len(a.marks), maxMarks)
	}
	if row, ok := a.Row(); !ok || row.State != spec.AgentStopped || !row.Since.Equal(last.Add(time.Minute)) {
		t.Errorf("the row is %+v %v, want stopped at the last end", row, ok)
	}
	if row, _ := before.Row(); row.State != spec.AgentRunning || len(before.marks) != 1 {
		t.Errorf("the copy moved: %+v", row)
	}
}

// A sign of life moves the row's seen time forward and never back.
func TestASignOfLifeMovesForwardOnly(t *testing.T) {
	t.Parallel()
	a := From(&spec.AgentState{State: spec.AgentRunning, Machine: "box", Launcher: "tmux", Since: at, Seen: at})
	a.Saw(at.Add(time.Minute))
	a.Saw(at)
	if row, _ := a.Row(); !row.Seen.Equal(at.Add(time.Minute)) || !row.Since.Equal(at) {
		t.Errorf("the row is %+v, want seen a minute on", row)
	}
	if _, ok := From(nil).Row(); ok {
		t.Error("no marks make a row")
	}
}
