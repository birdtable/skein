package cmd

import (
	"testing"

	"github.com/birdtable/skein/internal/facts/ledger"
)

// sentTickets is the ticket each sent line for agent names, in order.
func sentTickets(t *testing.T, agent string) []string {
	t.Helper()
	ls, _, err := ledger.Read(envDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range ls {
		if l.Action == ledger.Sent && l.Agent == agent {
			out = append(out, l.Ticket)
		}
	}
	return out
}

// sendTwice sends builder a note on the ticket --ticket names, its text naming
// none, then a note naming no ticket at all; a send that fails ends the test.
func sendTwice(t *testing.T) {
	t.Helper()
	p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 4

[agents]
hub = { kind = "lead", start = "on-demand", repo = "me/acme" }
builder = { kind = "builder", start = "on-demand", reports_to = "hub", repo = "me/acme" }
`)
	p.worktree(t, "hub")
	p.worktree(t, "builder")
	dryRun(t, false)
	swap(t, &deliveredWithin, 0)
	if out, code := capture(t, func() int {
		return Send(SendOptions{File: p.file, Name: "builder", Text: "B-1 is yours", Ticket: "https://github.com/acme/tidy/issues/15"})
	}); code != 0 {
		t.Fatalf("send --ticket: exit %d\n%s", code, out)
	}
	if out, code := capture(t, func() int { return Send(SendOptions{File: p.file, Name: "builder", Text: "and the review after it"}) }); code != 0 {
		t.Fatalf("send: exit %d\n%s", code, out)
	}
}

// #1629: send writes the dispatch's ticket on its ledger line, the one
// --ticket names when the text names none, as owner/repo#N: the index takes
// that line's ticket as the work item of the session the note goes to. A note
// with no ticket, by flag or by url, writes none, even to an agent whose last
// note named one: its run reads unattributed, never as the last item's.
//
// What it costs when this fails: a session a dispatch started works its
// ticket unattributed, and the tokens it spends count against no item; or a
// note about other work charges its session to the ticket before it.
func TestSendWritesTheDispatchsTicketAndANoteWithNoneWritesNone(t *testing.T) { //nolint:paralleltest // serial: it swaps the dry run and deliveredWithin, the package's own
	sendTwice(t)
	got := sentTickets(t, "builder")
	if len(got) != 2 || got[0] != "acme/tidy#15" || got[1] != "" {
		t.Errorf("the sent lines name %q, want acme/tidy#15 and then none", got)
	}
}
