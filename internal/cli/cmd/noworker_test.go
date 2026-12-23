package cmd

import (
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ends is the closing words of out: the last line that opens a closing.
func ends(out string) []string {
	var got []string
	for line := range strings.SplitSeq(out, "\n") {
		for _, w := range []string{"done ", "needs you ", "stopped at ", "refused ", "failed "} {
			if strings.HasPrefix(strings.TrimSpace(line)+" ", w) {
				got = append(got, strings.Join(strings.Fields(line), " "))
			}
		}
	}
	return got
}

// A send whose note is in the inbox ends once, on words that say it is
// posted, whatever came of the wake: no worker to take it, a worker that
// refuses or fails, an Engine that can't be started, or a wake done. The exit
// code is the wake's own.
//
// What it costs when this fails: the last line of a send that posted its note
// says refused, so its sender sends it again and the agent reads it twice.
func TestASendSaysInOneEndingThatItsNoteIsPosted(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and the inbox
	did := func(code int, a spec.EngineAction) *fakeDoor {
		return &fakeDoor{upAt: 1, applied: func(spec.EngineCommand) (spec.EngineApplied, bool) {
			return spec.EngineApplied{Code: code, Actions: []spec.EngineAction{a}}, true
		}}
	}
	for _, c := range []struct { //nolint:paralleltest // serial: each case swaps EngineDoor and the inbox
		name string
		door *fakeDoor
		code int
		word string
		says string
	}{
		{"no worker", &fakeDoor{upAt: 1}, 4, "needs you", "builder is not woken: skein-engine has no worker for that fleet"},
		{"the worker refuses", did(5, spec.EngineAction{Action: "refused builder", Outcome: spec.EngineActionRefused, Reason: "the cap"}), 5, "needs you", "refused builder: the cap"},
		{"the Engine went down after the post, and can't be started", &fakeDoor{upAt: 1, applyErr: spec.ErrEngineDown}, 4, "needs you", "skein engine start"},
		{"woken", did(0, spec.EngineAction{Action: "started builder", Outcome: spec.EngineActionDone}), 0, "done", "the Engine's worker applied it"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Cleanup(inbox.Register())
			p := newProject(t, parkRoster)
			p.worktree(t, "builder")
			dryRun(t, false)
			swap(t, &EngineDoor, func(string) spec.EngineDoor { return c.door })
			out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder", Text: "B-1 is yours"}) })
			got := ends(out)
			if code != c.code || len(got) != 1 || !strings.HasPrefix(got[0], c.word+" the note is posted") {
				t.Fatalf("exit %d, want %d; it ends on %q\n%s", code, c.code, got, out)
			}
			if all := strings.Join(strings.Fields(out), " "); !strings.Contains(all, c.says) || strings.Contains(all, "nothing was done") {
				t.Errorf("it does not say %q, or says nothing was done:\n%s", c.says, out)
			}
			if n, err := inbox.Pending(envDirs(t), "acme", "builder"); err != nil || n != 1 {
				t.Errorf("%d notes in the inbox, %v; want the one", n, err)
			}
		})
	}
}

// A send that finds no Engine, and can start none, posts nothing: it ends
// once, refused, on words that say nothing was done.
//
// What it costs when this fails: its sender takes the note for posted, and
// the agent never reads it.
func TestASendWithNoEngineSaysNothingWasDone(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and the inbox
	t.Cleanup(inbox.Register())
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return &fakeDoor{} })
	out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder", Text: "B-1 is yours"}) })
	got := ends(out)
	if code != ending.Code(ending.NotReady) || len(got) != 1 || !strings.HasPrefix(got[0], "refused nothing was done") || strings.Contains(out, "posted") {
		t.Errorf("exit %d; it ends on %q\n%s", code, got, out)
	}
	if n, err := inbox.Pending(envDirs(t), "acme", "builder"); err != nil || n != 0 {
		t.Errorf("%d notes in the inbox, %v; want none", n, err)
	}
}

// start, stop and park answer the same for every agent of a fleet with no
// worker to take them: refused, not ready, nothing done, and why. An agent
// that a stop holds down, whose hold a start lifts first, is no other case.
//
// What it costs when this fails: of two agents of one fleet one is parked and
// the other refused, and nobody can say why.
func TestStartStopAndParkAnswerAlikeWithNoWorker(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	dryRun(t, false)
	agents := []string{"hub", "builder"}
	for _, a := range agents {
		p.worktree(t, a)
	}
	door := &fakeDoor{upAt: 1}
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
	first := ""
	asks := func(state, command string, run func(agent string) int) {
		t.Helper()
		for _, a := range agents {
			out, code := capture(t, func() int { return run(a) })
			got := ends(out)
			if code != ending.Code(ending.NotReady) || len(got) != 1 {
				t.Errorf("%s %s, %s: exit %d, want %d and one ending\n%s", command, a, state, code, ending.Code(ending.NotReady), out)
				continue
			}
			if first == "" {
				first = got[0]
			}
			if got[0] != first || !strings.Contains(got[0], "nothing was done") {
				t.Errorf("%s %s, %s, ends on %q, want %q", command, a, state, got[0], first)
			}
		}
	}
	start := func(a string) int { return Start(StartOptions{File: p.file, Name: a}) }
	stop := func(a string) int { return Stop(StopOptions{File: p.file, Name: a}) }
	park := func(a string) int { return Park(t.Context(), ParkOptions{File: p.file, Name: a}) }

	asks("down", "start", start)
	asks("down", "stop", stop)
	for _, a := range agents {
		p.fake.Hold("acme", a)
	}
	p.session(t, map[string]string{"hub": "idle", "builder": "idle"})
	asks("idle", "stop", stop)
	asks("idle", "park", park)
	p.gone(t)
	if err := holdsOf(envDirs(t), "acme").HoldStopped(t.Context(), agents, "stop --all", fleetNow()); err != nil {
		t.Fatal(err)
	}
	asks("held down", "start", start)
	if len(p.starts()) != 0 || len(door.sent) != 0 {
		t.Errorf("something was done: starts %v, sent %+v", p.starts(), door.sent)
	}
}
