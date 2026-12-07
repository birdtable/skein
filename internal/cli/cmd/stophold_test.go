package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/plan"
)

// heldRound is one round of up --apply --watch over p: the plan, printed,
// then applied, with a person's stop left held as the watch leaves it.
func heldRound(t *testing.T, p *project) string {
	t.Helper()
	out, _ := capture(t, func() int {
		fl, code := openFleet(envDirs(t), p.file)
		if fl == nil {
			return code
		}
		fl.Watching = true
		pl, code := planFor(context.Background(), fl)
		if code != 0 {
			return code
		}
		printPlan(pl)
		plan.Apply(context.Background(), pl, fl.Agents, fl.World.Observed, fl.deps(nil))
		return 0
	})
	return out
}

// gone is Claude's list with no session on it: the parked claude has exited.
func (p *project) gone(t *testing.T) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(p.claude, "fake-agents.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// #3601: skein stop --all holds an agent whose
// stand-down has not closed it yet, and its lead parks it to get it down.
// The park closes it and keeps the stop's hold, so neither a note sent to it
// nor a watch round starts it again; status says the stop holds it and lists
// the note, and the park says so too.
//
// What it costs when this fails: stop --all is no hard stop. The park turns
// the stop's hold into a park, the watch starts the agent on its next held
// note, and each start spends a session and sits at the trust dialog.
func TestAParkOfAStoppedAgentKeepsItDownWhateverIsSent(t *testing.T) {
	t.Cleanup(inbox.Register()) // the build wires the inbox in cmd/skein; a test wires its own
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || len(p.starts()) != 1 {
		t.Fatalf("up: exit %d starts %v\n%s", code, p.starts(), out)
	}
	p.session(t, map[string]string{"builder": "idle"})
	path, err := stoppedFile(envDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	// what stop --all leaves on an agent it asked and could not close yet
	if err := plan.HoldStopped(path, []string{"builder"}, "stop --all", fleetNow()); err != nil {
		t.Fatal(err)
	}

	out, code := capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) })
	if code != 0 || p.closes() != 1 || !strings.Contains(out, "builder is parked, and still held down by skein stop --all at") ||
		strings.Contains(out, "or a note sent to it") {
		t.Fatalf("park: exit %d closes %d\n%s", code, p.closes(), out)
	}
	if h, err := plan.ReadStopped(path); err != nil || h["builder"].Reason != "" || h["builder"].By != "stop --all" {
		t.Fatalf("the park did not keep the stop's hold: %+v %v", h, err)
	}
	p.gone(t)

	out, code = capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder", Text: "B-1 is yours"}) })
	if code != ending.Code(ending.Refused) || !strings.Contains(out, "builder is not woken: held down by skein stop --all") || len(p.starts()) != 1 {
		t.Fatalf("send: exit %d starts %v\n%s", code, p.starts(), out)
	}
	for range 2 {
		if out := heldRound(t, p); len(p.starts()) != 1 || !strings.Contains(out, "held down by skein stop --all") {
			t.Fatalf("a watch round started it: starts %v\n%s", p.starts(), out)
		}
	}

	rep, code := ReadStatus(context.Background(), envDirs(t), p.file)
	if code != 0 || len(rep.Agents) != 1 {
		t.Fatalf("status: exit %d %+v", code, rep.Agents)
	}
	if note := rep.Agents[0].Note; !strings.Contains(note, "held down by skein stop --all at") ||
		!strings.Contains(note, "nothing wakes it, and its notes wait until skein start builder --apply") || !strings.Contains(note, "held: send-") {
		t.Errorf("status's note: %q", note)
	}
}

// #3601, the inventory lead on 1 Dec: a notice skein files itself, a watch
// finding, waits in a parked agent's inbox for its next start and wakes
// nothing; a note an agent sent still wakes it.
//
// What it costs when this fails: a lead parked through a shutdown is started
// with no ticket, ten minutes later, because a builder of its went idle.
func TestAWatchFindingWakesNoParkedAgent(t *testing.T) {
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 || len(p.starts()) != 1 {
		t.Fatalf("up: exit %d starts %v\n%s", code, p.starts(), out)
	}
	p.session(t, map[string]string{"builder": "idle"})
	if out, code := capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) }); code != 0 {
		t.Fatalf("park: exit %d\n%s", code, out)
	}
	p.gone(t)
	// as the watch posts a finding: its own id, from the agent it is about, not quiet
	finding := inbox.Note{ID: "20261201T232900.000-ab12", At: fleetNow().UTC(), From: "builder-2", Text: "builder-2 is idle with nothing to do"}
	if err := inbox.Post(envDirs(t), "acme", "builder", finding); err != nil {
		t.Fatal(err)
	}
	if out := heldRound(t, p); len(p.starts()) != 1 || !strings.Contains(out, plan.ParkedNote) {
		t.Fatalf("a finding woke it: starts %v\n%s", p.starts(), out)
	}
	if err := inbox.Post(envDirs(t), "acme", "builder", inbox.Note{ID: "send-1", At: fleetNow().UTC(), From: "hub", Text: "B-1 is yours"}); err != nil {
		t.Fatal(err)
	}
	if out := heldRound(t, p); len(p.starts()) != 2 {
		t.Fatalf("a sent note did not wake it: starts %v\n%s", p.starts(), out)
	}
}

// #3601, asked 3: stop --all says how many notes it leaves held, and for
// whom, since nothing wakes an agent it holds.
//
// What it costs when this fails: the operator stops the fleet and does not
// know a lead's note waits, to land on whichever start comes first.
func TestAFleetStopSaysTheNotesItLeavesHeld(t *testing.T) {
	t.Cleanup(inbox.Register()) // the build wires the inbox in cmd/skein; a test wires its own
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	for _, id := range []string{"send-1", "send-2"} {
		if err := inbox.Post(envDirs(t), "acme", "builder", inbox.Note{ID: id, At: fleetNow().UTC(), From: "hub", Text: "B-1 is yours"}); err != nil {
			t.Fatal(err)
		}
	}
	out, code := capture(t, func() int { return Stop(StopOptions{File: p.file, All: true}) })
	if code != 0 || !strings.Contains(out, "held builder down until skein up --apply: a running watch leaves it; 2 notes held: builder 2; nothing wakes an agent a stop holds, so they wait until skein start <name> --apply") {
		t.Fatalf("stop --all: exit %d\n%s", code, out)
	}
}
