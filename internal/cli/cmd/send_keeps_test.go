package cmd

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
)

// keepsRoster is a lead and three on-demand seats, each with its folder.
const keepsRoster = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 8

[send]
wait = "300ms"

[agents]
hub = { kind = "lead", start = "on-demand", repo = "me/acme" }
builder-1 = { kind = "builder", start = "on-demand", reports_to = "hub", repo = "me/acme" }
builder-2 = { kind = "builder", start = "on-demand", reports_to = "hub", repo = "me/acme" }
builder-3 = { kind = "builder", start = "on-demand", reports_to = "hub", repo = "me/acme" }
`

// landed is a note that points at a pull request already merged when it is
// sent, the way a lead's batch after a drain does: every ticket reads closed.
func landed(t *testing.T) *project {
	t.Helper()
	p := newProject(t, keepsRoster)
	for _, a := range []string{"hub", "builder-1", "builder-2", "builder-3"} {
		p.worktree(t, a)
	}
	dryRun(t, false)
	swap(t, &deliveredWithin, 0)
	swap(t, &ticketState, func(context.Context, string) (string, error) { return "closed|v1", nil })
	return p
}

// noneDropped fails for each dropped line in acme's ledger.
func noneDropped(t *testing.T) {
	t.Helper()
	ls, _, err := ledger.Read(envDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range ls {
		if l.Action == ledger.Dropped {
			t.Errorf("a note was dropped unread: %+v", l)
		}
	}
}

// A batch of sends to several seats in one go, each note pointing at a
// pull request that had landed before it was sent, leaves every note with
// its seat: held in its inbox or handed to the start that woke it, and none
// dropped, and no send says nothing is held.
//
// What it costs when this fails: a lead's batch after a drain is reported
// delivered, "nothing is held", and two of five seats never hear of their
// next ticket (#4694, 8 Dec).
func TestABatchOfSendsToSeveralSeatsLeavesEachNoteWithItsSeat(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, deliveredWithin and ticketState, the package's own
	p := landed(t)
	seats := []string{"builder-1", "builder-2", "builder-3"}
	for _, s := range seats {
		out, code := capture(t, func() int {
			return Send(SendOptions{File: p.file, Name: s, Text: "https://github.com/acme/tidy/pull/7 landed; " + s + " takes the next"})
		})
		if code != 0 || strings.Contains(out, "nothing is held") || strings.Contains(out, "dropped") {
			t.Errorf("the send to %s: exit %d\n%s", s, code, out)
		}
	}
	noneDropped(t)
	for _, s := range seats {
		n, err := inbox.Pending(envDirs(t), "acme", s)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 && !slices.ContainsFunc(p.starts(), func(c string) bool { return strings.Contains(c, s) }) {
			t.Errorf("%s's note is neither held nor handed to its start: starts %v", s, p.starts())
		}
	}
}

// A send while a round holds the fleet's turn past [send] wait leaves its
// note held and says where it waits; a release once the turn is free
// delivers it, and drops nothing, its ticket closed or not.
//
// What it costs when this fails: a note sent during a busy round is lost
// between the send and the round, and the sender is told it was delivered.
func TestASendRacingARoundKeepsItsNoteUntilAReleaseDeliversIt(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run, serving and ticketState, the package's own
	p := landed(t)
	serving.Store(true)
	t.Cleanup(func() { serving.Store(false) })
	held, ok := loop.Turn(t.Context(), "acme")
	if !ok {
		t.Fatal("no turn on a free fleet")
	}
	done := make(chan struct{})
	var out string
	var code int
	go func() {
		out, code = capture(t, func() int {
			return Send(SendOptions{File: p.file, Name: "builder-2", Text: "https://github.com/acme/tidy/pull/7 landed; yours next"})
		})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the send waited out the round")
	}
	held()
	if code != ending.Code(ending.Busy) || !strings.Contains(strings.Join(strings.Fields(out), " "), "waits in its inbox") {
		t.Fatalf("the send under a held turn: exit %d\n%s", code, out)
	}
	if n, err := inbox.Pending(envDirs(t), "acme", "builder-2"); err != nil || n != 1 {
		t.Fatalf("held for builder-2 after the send: %d, %v; want its note", n, err)
	}
	out, code = capture(t, func() int { return Release(ReleaseOptions{File: p.file, Name: "builder-2"}) })
	if code != 0 || strings.Contains(out, "nothing is held") {
		t.Errorf("the release once the turn is free: exit %d\n%s", code, out)
	}
	noneDropped(t)
}
