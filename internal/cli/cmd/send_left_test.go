package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
)

// A note sent to an agent a stop holds down stays in its inbox until a
// start, and the ledger says so: the sender's refusal is on its own screen
// only, so without the line a note that never arrived can be traced from
// "sent" to nothing.
//
// What it costs when this fails: a fleet's seven unanswered notes in a day
// cannot be told from a lost write; each is a stopped agent's, held by
// design, and the ledger names none of them.
func TestANoteLeftHeldForAStoppedAgentIsInTheLedger(t *testing.T) { //nolint:paralleltest // serial: it swaps con.DryRun(), and the inbox is wired process-wide
	t.Cleanup(inbox.Register()) // the build wires the inbox in cmd/skein; a test wires its own
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	dryRun(t, false)
	if out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); code != 0 {
		t.Fatalf("up: exit %d\n%s", code, out)
	}
	p.session(t, map[string]string{"builder": "idle"})
	if err := holdsOf(envDirs(t), "acme").HoldStopped([]string{"builder"}, "stop --all", fleetNow()); err != nil {
		t.Fatal(err)
	}
	if out, code := capture(t, func() int { return Park(t.Context(), ParkOptions{File: p.file, Name: "builder"}) }); code != 0 {
		t.Fatalf("park: exit %d\n%s", code, out)
	}
	p.gone(t)

	out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder", Text: "B-1 is yours"}) })
	if code != ending.Code(ending.Refused) {
		t.Fatalf("send: exit %d\n%s", code, out)
	}
	ls, _, err := ledger.Read(envDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	var left []ledger.Line
	for _, l := range ls {
		if l.Action == ledger.NoteLeft {
			left = append(left, l)
		}
	}
	if len(left) != 1 || left[0].Agent != "builder" || !strings.Contains(left[0].Reason, "held down by skein stop --all") {
		t.Fatalf("the ledger's lines for a note left held: %+v", left)
	}
}
